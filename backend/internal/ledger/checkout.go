package ledger

import (
 "context"
 "errors"
 "log/slog"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/paymongo"
 "github.com/jackc/pgx/v5"
)

type CheckoutInput struct {
 FeeID string `json:"feeId"`
 Period
 AmountCentavos int64 `json:"amountCentavos"`
 ClientOpID string `json:"clientOpId"`
 ReturnMode string `json:"returnMode,omitempty"`
}
type Checkout struct {
 ID string `json:"id"`
 PaymentID string `json:"paymentId"`
 FeeID string `json:"feeId"`
 Period
 AmountCentavos int64 `json:"amountCentavos"`
 ReferenceNumber string `json:"referenceNumber"`
 Status string `json:"status"`
 CheckoutURL string `json:"checkoutUrl,omitempty"`
}
const checkoutCols=`c.id::text,c.payment_id::text,p.fee_id::text,p.period_year,p.period_month,p.amount_centavos,c.reference_number,c.status,CASE WHEN c.status='pending' THEN COALESCE(c.checkout_url,'') ELSE '' END`
func scanCheckout(row pgx.Row)(Checkout,error){var c Checkout;e:=row.Scan(&c.ID,&c.PaymentID,&c.FeeID,&c.Year,&c.Month,&c.AmountCentavos,&c.ReferenceNumber,&c.Status,&c.CheckoutURL);return c,e}
func(s Service) Checkout(ctx context.Context,u auth.User,id string)(Checkout,error){
 if e:=Permit(u,"checkout.create");e!=nil{return Checkout{},e};if !ValidID(id){return Checkout{},Bad("Invalid checkout ID")}
 c,e:=scanCheckout(s.Auth.DB.QueryRow(ctx,`SELECT `+checkoutCols+` FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id JOIN users u ON u.id=p.payer_id WHERE c.id=$1 AND p.payer_id=$2 AND u.institution_id=$3`,id,u.ID,u.InstitutionID));return c,Translate(e)
}
func(s Service) CreateCheckout(ctx context.Context,u auth.User,session string,in CheckoutInput)(c Checkout,err error){
 if in.ReturnMode!=""&&in.ReturnMode!="browser"{return c,Bad("Invalid checkout return mode")}
 if !ValidID(in.FeeID)||!ValidID(in.ClientOpID)||!ValidAmount(in.AmountCentavos){return c,Bad("Invalid fee, amount or client operation ID")};if err=in.Period.Validate();err!=nil{return}
 var name string;var created bool
 err=s.write(ctx,u,session,"checkout.create",func(tx pgx.Tx)error{
  existing,e:=scanCheckout(tx.QueryRow(ctx,`SELECT `+checkoutCols+` FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id WHERE p.client_op_id=$1 AND p.payer_id=$2`,in.ClientOpID,u.ID));if e==nil{if existing.FeeID!=in.FeeID||existing.Period!=in.Period||existing.AmountCentavos!=in.AmountCentavos{return Conflict("Idempotency key already used")};c=existing;return nil};if !errors.Is(e,pgx.ErrNoRows){return e}
  var fee,paid,reserved int64
  e=tx.QueryRow(ctx,`SELECT f.name,f.amount_centavos FROM fees f JOIN users u ON u.id=$2 AND u.institution_id=f.institution_id WHERE f.id=$1 AND f.institution_id=$3 AND f.status='active' AND f.deleted_at IS NULL AND u.role='payer' AND (f.program='All Levels' OR f.program=u.program) FOR UPDATE OF f`,in.FeeID,u.ID,u.InstitutionID).Scan(&name,&fee);if e!=nil{return e}
  e=tx.QueryRow(ctx,`SELECT COALESCE(sum(p.amount_centavos) FILTER(WHERE p.status='posted'),0)::bigint,COALESCE(sum(p.amount_centavos) FILTER(WHERE p.status='pending' AND c.status='pending'),0)::bigint FROM payments p LEFT JOIN checkout_sessions c ON c.payment_id=p.id WHERE p.payer_id=$1 AND p.fee_id=$2 AND p.period_year=$3 AND p.period_month=$4 AND p.deleted_at IS NULL`,u.ID,in.FeeID,in.Year,in.Month).Scan(&paid,&reserved);if e!=nil{return e};if in.AmountCentavos>fee-paid-reserved{return Conflict("Amount exceeds the available unpaid balance; check existing pending checkouts")}
  var pid,ref string
  e=tx.QueryRow(ctx,`WITH generated AS (SELECT gen_random_uuid() AS id) INSERT INTO payments(id,payer_id,fee_id,period_year,period_month,amount_centavos,method,status,reference_no,client_op_id) SELECT id,$1,$2,$3,$4,$5,'paymongo','pending','LDG-'||upper(replace(id::text,'-','')),$6 FROM generated RETURNING id::text,reference_no`,u.ID,in.FeeID,in.Year,in.Month,in.AmountCentavos,in.ClientOpID).Scan(&pid,&ref);if e!=nil{return e}
  c=Checkout{PaymentID:pid,FeeID:in.FeeID,Period:in.Period,AmountCentavos:in.AmountCentavos,ReferenceNumber:ref,Status:"pending"}
  e=tx.QueryRow(ctx,`INSERT INTO checkout_sessions(payment_id,reference_number,live_mode,rate_bps) VALUES($1,$2,$3,$4) RETURNING id::text`,pid,ref,s.Auth.Config.PayMongoLive,s.Auth.Config.CommissionBPS).Scan(&c.ID);if e!=nil{return e}
  if e=Audit(ctx,tx,u,"checkout.created",pid);e!=nil{return e};created=true;return nil
 });if err!=nil{return c,err};if !created{return c,nil}
 // Never retry a creation request automatically. If its outcome is uncertain,
 // retain the pending reservation for reconciliation rather than charging twice.
 cfg:=s.Auth.Config;client:=paymongo.Client{Key:cfg.PayMongoKey}
 returnURL:=cfg.PublicAPIURL+"/v1/pay/return?checkoutId="+c.ID;if in.ReturnMode=="browser"{returnURL+="&mode=browser"}
 remote,e:=client.Create(ctx,name,c.ReferenceNumber,returnURL,c.AmountCentavos,cfg.PayMongoMethods)
 saveCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 if e!=nil{var he *paymongo.HTTPError;if errors.As(e,&he)&&(he.Status==400||he.Status==401||he.Status==403||he.Status==422){if _,saveErr:=s.Auth.DB.Exec(saveCtx,`UPDATE checkout_sessions SET status='failed',updated_at=now() WHERE id=$1 AND status='pending' AND provider_session_id IS NULL`,c.ID);saveErr!=nil{return c,saveErr}};return c,&Error{502,"checkout_unavailable","Checkout creation could not be confirmed. Check checkout status before trying again."}}
 if remote.Attributes.Live!=nil&&*remote.Attributes.Live!=cfg.PayMongoLive{return c,errors.New("provider mode mismatch")}
 if remote.Attributes.Reference!=""&&remote.Attributes.Reference!=c.ReferenceNumber{return c,errors.New("provider reference mismatch")}
 tx,e:=s.Auth.DB.Begin(saveCtx);if e!=nil{return c,e};defer tx.Rollback(saveCtx)
 tag,e:=tx.Exec(saveCtx,`UPDATE checkout_sessions SET provider_session_id=$2,checkout_url=$3,updated_at=now() WHERE id=$1 AND (provider_session_id IS NULL OR provider_session_id=$2)`,c.ID,remote.ID,remote.Attributes.URL);if e!=nil{return c,e};if tag.RowsAffected()!=1{return c,errors.New("provider session mismatch")}
 if _,e=tx.Exec(saveCtx,`INSERT INTO jobs(kind,payload,run_at) VALUES('checkout_reconcile',jsonb_build_object('checkoutId',$1::text),now()+interval '10 minutes')`,c.ID);e!=nil{return c,e};if e=tx.Commit(saveCtx);e!=nil{return c,e};return s.Checkout(saveCtx,u,c.ID)
}

// SettleCheckout receives a verified provider event or a server-authenticated
// retrieval. The payment, commission, journal, receipt job and event are atomic.
func(s Service) SettleCheckout(ctx context.Context,remote paymongo.Session,eventID string)(bool,error){
 if !paymongo.ValidSession(remote.ID)||remote.Attributes.Reference==""{return false,Bad("Invalid provider session")}
 cfg:=s.Auth.Config;if remote.Attributes.Live!=nil&&*remote.Attributes.Live!=cfg.PayMongoLive{return false,Bad("Provider mode mismatch")}
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return false,e};defer tx.Rollback(context.Background())
 var institution string
 e=tx.QueryRow(ctx,`SELECT u.institution_id::text FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id JOIN users u ON u.id=p.payer_id WHERE c.reference_number=$1`,remote.Attributes.Reference).Scan(&institution)
 if errors.Is(e,pgx.ErrNoRows){return false,NotFound()};if e!=nil{return false,e}
 if _,e=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR NO KEY UPDATE`,institution);e!=nil{return false,e}
 var cid,pid,status,paymentStatus,payer string;var providerID,oldProviderPayment *string;var amount int64;var bps int;var live bool
 e=tx.QueryRow(ctx,`SELECT c.id::text,p.id::text,c.status,p.status,p.payer_id::text,c.provider_session_id,c.provider_payment_id,p.amount_centavos,c.rate_bps,c.live_mode FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id WHERE c.reference_number=$1 FOR UPDATE OF c,p`,remote.Attributes.Reference).Scan(&cid,&pid,&status,&paymentStatus,&payer,&providerID,&oldProviderPayment,&amount,&bps,&live);if e!=nil{return false,e}
 if live!=cfg.PayMongoLive||(providerID!=nil&&*providerID!=remote.ID){return false,Bad("Provider checkout does not match")}
 var paid *paymongo.Payment
 for i:=range remote.Attributes.Payments{p:=&remote.Attributes.Payments[i];if p.Attributes.Status=="paid"{if paid!=nil{return false,Bad("Multiple paid provider transactions")};paid=p}}
 if paid==nil{
  if eventID!=""{return false,Bad("Paid event contains no paid payment")}
  if remote.Attributes.Status=="expired"&&status=="pending"{_,e=tx.Exec(ctx,`UPDATE checkout_sessions SET status='expired',updated_at=now() WHERE id=$1`,cid);if e!=nil{return false,e};return true,tx.Commit(ctx)}
  return status!="pending",tx.Commit(ctx)
 }
 a:=paid.Attributes
 if !paymongo.ValidPayment(paid.ID)||a.Amount!=amount||a.Currency!="PHP"||(a.Live!=nil&&*a.Live!=live)||a.Fee==nil||a.Net==nil||*a.Fee<0||*a.Net<0||*a.Net>amount||*a.Fee>amount-*a.Net{return false,Bad("Provider payment amount, currency or fee does not match")}
 if oldProviderPayment!=nil&&*oldProviderPayment!=paid.ID{return false,Bad("Provider payment mismatch")}
 if eventID!=""{tag,e:=tx.Exec(ctx,`INSERT INTO webhook_events(provider,event_key,event_type) VALUES('paymongo',$1,'checkout_session.payment.paid') ON CONFLICT(provider,event_key) DO NOTHING`,eventID);if e!=nil{return false,e};if tag.RowsAffected()==0{return true,tx.Commit(ctx)}}
 if status=="paid"&&(paymentStatus=="posted"||paymentStatus=="void"){return true,tx.Commit(ctx)}
 if paymentStatus!="pending"{return false,Conflict("Payment cannot be posted")}
 if _,e=tx.Exec(ctx,`UPDATE checkout_sessions SET status='paid',provider_session_id=$2,provider_payment_id=$3,updated_at=now() WHERE id=$1`,cid,remote.ID,paid.ID);e!=nil{return false,e}
 if _,e=tx.Exec(ctx,`UPDATE payments SET status='posted',recorded_at=now(),updated_at=now(),version=version+1 WHERE id=$1 AND status='pending'`,pid);e!=nil{return false,e}
 if e=recordCommission(ctx,tx,institution,pid,amount,amount-*a.Net,*a.Net,bps,false);e!=nil{return false,e}
 p,e:=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4`,institution,"payer",payer,pid));if e!=nil{return false,e}
 if _,e=tx.Exec(ctx,`INSERT INTO audit_logs(institution_id,actor_id,action,entity_id) VALUES($1,NULL,'payment.paymongo_posted',$2)`,institution,pid);e!=nil{return false,e}
 var overpaid bool
 e=tx.QueryRow(ctx,`SELECT COALESCE(sum(p.amount_centavos),0)>f.amount_centavos FROM fees f JOIN payments p ON p.fee_id=f.id WHERE f.id=$1 AND p.payer_id=$2 AND p.period_year=$3 AND p.period_month=$4 AND p.status='posted' GROUP BY f.amount_centavos`,p.FeeID,payer,p.Year,p.Month).Scan(&overpaid);if e!=nil{return false,e}
 if overpaid{if _,e=tx.Exec(ctx,`INSERT INTO audit_logs(institution_id,action,entity_id) VALUES($1,'payment.overpayment',$2)`,institution,pid);e!=nil{return false,e}}
 if e=queuePaymentNotice(ctx,tx,pid,"payment_receipt");e!=nil{return false,e};return true,tx.Commit(ctx)
}

// A leased PostgreSQL job is safe to retry because it only reads the provider
// and settlement is idempotent. No checkout is recreated by this worker.
func(s Service) RunCheckoutWorker(ctx context.Context){
 ticker:=time.NewTicker(30*time.Second);defer ticker.Stop()
 for{for i:=0;i<20&&ctx.Err()==nil;i++{worked,e:=s.reconcileJob(ctx);if e!=nil{slog.Warn("checkout reconciliation deferred");break};if !worked{break}};select{case <-ctx.Done():return;case <-ticker.C:}}
}
func(s Service) reconcileJob(ctx context.Context)(bool,error){
 var jobID,checkoutID string
 e:=s.Auth.DB.QueryRow(ctx,`WITH next AS (SELECT id FROM jobs WHERE kind='checkout_reconcile' AND status IN ('pending','running') AND run_at<=now() ORDER BY priority DESC,run_at FOR UPDATE SKIP LOCKED LIMIT 1) UPDATE jobs j SET status='running',attempts=attempts+1,locked_at=now(),run_at=now()+interval '2 minutes',updated_at=now() FROM next WHERE j.id=next.id RETURNING j.id::text,j.payload->>'checkoutId'`).Scan(&jobID,&checkoutID)
 if errors.Is(e,pgx.ErrNoRows){return false,nil};if e!=nil{return false,e}
 var status string;var provider *string;var live bool
 e=s.Auth.DB.QueryRow(ctx,`SELECT status,provider_session_id,live_mode FROM checkout_sessions WHERE id=$1`,checkoutID).Scan(&status,&provider,&live)
 done:=false
 if e==nil{if status!="pending"{done=true}else if provider!=nil&&live==s.Auth.Config.PayMongoLive{client:=paymongo.Client{Key:s.Auth.Config.PayMongoKey};var remote paymongo.Session;remote,e=client.Retrieve(ctx,*provider);if e==nil{done,e=s.SettleCheckout(ctx,remote,"")}}}
 next:="pending";if done&&e==nil{next="succeeded"}
 saveCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 _,saveErr:=s.Auth.DB.Exec(saveCtx,`UPDATE jobs SET status=$2,locked_at=NULL,run_at=now()+interval '10 minutes',updated_at=now() WHERE id=$1`,jobID,next);if saveErr!=nil{return true,saveErr};return true,e
}
