package ledger

import (
 "context"
 "errors"
 "log/slog"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/xendit"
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
  e=tx.QueryRow(ctx,`WITH generated AS (SELECT gen_random_uuid() AS id) INSERT INTO payments(id,payer_id,fee_id,period_year,period_month,amount_centavos,method,status,reference_no,client_op_id) SELECT id,$1,$2,$3,$4,$5,'xendit','pending','LDG-'||upper(replace(id::text,'-','')),$6 FROM generated RETURNING id::text,reference_no`,u.ID,in.FeeID,in.Year,in.Month,in.AmountCentavos,in.ClientOpID).Scan(&pid,&ref);if e!=nil{return e}
  c=Checkout{PaymentID:pid,FeeID:in.FeeID,Period:in.Period,AmountCentavos:in.AmountCentavos,ReferenceNumber:ref,Status:"pending"}
  e=tx.QueryRow(ctx,`INSERT INTO checkout_sessions(payment_id,reference_number,live_mode,rate_bps) VALUES($1,$2,$3,$4) RETURNING id::text`,pid,ref,s.Auth.Config.XenditLive,s.Auth.Config.CommissionBPS).Scan(&c.ID);if e!=nil{return e}
  if _,e=tx.Exec(ctx,`INSERT INTO jobs(kind,payload,run_at) VALUES('checkout_reconcile',jsonb_build_object('checkoutId',$1::text),now()+interval '10 minutes')`,c.ID);e!=nil{return e};if e=Audit(ctx,tx,u,"checkout.created",pid);e!=nil{return e};created=true;return nil
 });if err!=nil{return c,err};if !created{return c,nil}
 // Never retry a creation request automatically. If its outcome is uncertain,
 // retain the pending reservation for reconciliation rather than charging twice.
 cfg:=s.Auth.Config;client:=xendit.Client{Key:cfg.XenditKey,Live:cfg.XenditLive}
 returnURL:=cfg.PublicAPIURL+"/v1/pay/return?checkoutId="+c.ID;if in.ReturnMode=="browser"{returnURL+="&mode=browser"}
 remote,e:=client.Create(ctx,name,c.ReferenceNumber,returnURL,c.AmountCentavos,cfg.XenditChannels)
 saveCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 if e!=nil{if xendit.ValidSession(remote.ID)&&remote.Reference==c.ReferenceNumber&&remote.Amount!=nil&&int64(*remote.Amount)==c.AmountCentavos&&remote.Currency=="PHP"{if _,saveErr:=s.Auth.DB.Exec(saveCtx,`UPDATE checkout_sessions SET provider_session_id=$2,updated_at=now() WHERE id=$1 AND provider_session_id IS NULL`,c.ID,remote.ID);saveErr!=nil{return c,saveErr}};var he *xendit.HTTPError;if errors.As(e,&he)&&(he.Status==400||he.Status==401||he.Status==403||he.Status==404){if _,saveErr:=s.Auth.DB.Exec(saveCtx,`UPDATE checkout_sessions SET status='failed',updated_at=now() WHERE id=$1 AND status='pending' AND provider_session_id IS NULL`,c.ID);saveErr!=nil{return c,saveErr}};return c,&Error{502,"checkout_unavailable","Checkout creation could not be confirmed. Check checkout status before trying again."}}
 tag,e:=s.Auth.DB.Exec(saveCtx,`UPDATE checkout_sessions SET provider_session_id=$2,checkout_url=$3,updated_at=now() WHERE id=$1 AND (provider_session_id IS NULL OR provider_session_id=$2)`,c.ID,remote.ID,remote.URL);if e!=nil{return c,e};if tag.RowsAffected()!=1{return c,errors.New("provider session mismatch")};return s.Checkout(saveCtx,u,c.ID)
}

// GatherCheckout verifies remote data without holding a database transaction.
type VerifiedCheckout struct{ID,Reference,Status,PaymentID string; Gross,Net int64; Ready bool}
func(s Service) GatherCheckout(ctx context.Context,id,reference string)(VerifiedCheckout,error){
 var v VerifiedCheckout;var amount int64;var live bool;var storedID *string
 e:=s.Auth.DB.QueryRow(ctx,`SELECT p.amount_centavos,c.live_mode,c.provider_session_id FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id WHERE c.reference_number=$1 AND p.method='xendit'`,reference).Scan(&amount,&live,&storedID);if errors.Is(e,pgx.ErrNoRows){return v,NotFound()};if e!=nil{return v,e}
 cfg:=s.Auth.Config;if !xendit.ValidSession(id)||live!=cfg.XenditLive||storedID!=nil&&*storedID!=id{return v,Bad("Provider checkout does not match")}
 client:=xendit.Client{Key:cfg.XenditKey,Live:cfg.XenditLive};remote,e:=client.Retrieve(ctx,id);if e!=nil{return v,&Error{502,"provider_unavailable","Checkout could not be verified"}}
 if remote.Reference!=reference||remote.Amount==nil||int64(*remote.Amount)!=amount||remote.Currency!="PHP"{return v,Bad("Provider checkout amount, currency or reference does not match")}
 v=VerifiedCheckout{ID:id,Reference:reference,Status:remote.Status,PaymentID:remote.PaymentID,Gross:amount}
 if remote.Status!="COMPLETED"{return v,nil};if !xendit.ValidPayment(remote.PaymentID){return v,Bad("Invalid provider payment ID")}
 t,e:=client.Transaction(ctx,remote.PaymentID,"PAYMENT");if e!=nil&&!errors.Is(e,xendit.ErrNotReady){return v,&Error{502,"provider_unavailable","Payment transaction could not be verified"}}
 if t.ProductID!=""{
  if t.Currency!="PHP"||t.Cashflow!="MONEY_IN"||t.Amount==nil||int64(*t.Amount)!=amount||(t.NetCurrency!=""&&t.NetCurrency!="PHP")||(t.Net!=nil&&int64(*t.Net)>amount){return v,Bad("Provider payment amount, currency or cashflow does not match")}
  if t.Status!="SUCCESS"&&t.Status!="PENDING"{return v,Bad("Provider payment transaction is not successful")}
  if t.Status=="SUCCESS"&&t.Net!=nil&&t.NetCurrency=="PHP"{net:=int64(*t.Net);total,feeErr:=t.Fee.Total();switch t.Fee.Status{case "COMPLETED","NOT_APPLICABLE":v.Ready=true;case "PENDING":v.Ready=feeErr==nil&&total>0&&total==amount-net};if v.Ready{v.Net=net;return v,nil}}
 }
 // Test accounts may not expose fee/transaction data promptly. Never use this
 // fallback for a mismatched or terminal unsuccessful transaction.
 if !cfg.XenditLive&&!remote.Updated.IsZero()&&time.Since(remote.Updated)>=2*time.Minute{v.Ready=true;v.Net=amount;slog.Warn("test checkout settled without provider fee")}
 return v,nil
}

// SettleCheckout receives a verified provider event or a server-authenticated
// retrieval. The payment, commission, journal, receipt job and event are atomic.
func(s Service) SettleCheckout(ctx context.Context,remote VerifiedCheckout,event string)(bool,error){
 if !xendit.ValidSession(remote.ID)||remote.Reference==""{return false,Bad("Invalid provider session")}
 cfg:=s.Auth.Config
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return false,e};defer tx.Rollback(context.Background())
 var institution string
 e=tx.QueryRow(ctx,`SELECT u.institution_id::text FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id JOIN users u ON u.id=p.payer_id WHERE c.reference_number=$1 AND p.method='xendit'`,remote.Reference).Scan(&institution)
 if errors.Is(e,pgx.ErrNoRows){return false,NotFound()};if e!=nil{return false,e}
 if _,e=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR NO KEY UPDATE`,institution);e!=nil{return false,e}
 var cid,pid,status,paymentStatus,payer string;var providerID,oldProviderPayment *string;var amount int64;var bps int;var live bool
 e=tx.QueryRow(ctx,`SELECT c.id::text,p.id::text,c.status,p.status,p.payer_id::text,c.provider_session_id,c.provider_payment_id,p.amount_centavos,c.rate_bps,c.live_mode FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id WHERE c.reference_number=$1 AND p.method='xendit' FOR UPDATE OF c,p`,remote.Reference).Scan(&cid,&pid,&status,&paymentStatus,&payer,&providerID,&oldProviderPayment,&amount,&bps,&live);if e!=nil{return false,e}
 if live!=cfg.XenditLive||remote.Gross!=amount||(providerID!=nil&&*providerID!=remote.ID){return false,Bad("Provider checkout does not match")}
 if oldProviderPayment!=nil&&remote.PaymentID!=""&&*oldProviderPayment!=remote.PaymentID{return false,Bad("Provider payment mismatch")}
 if remote.Status=="COMPLETED"&&!remote.Ready{
  if status=="paid"&&(paymentStatus=="posted"||paymentStatus=="void"){return true,tx.Commit(ctx)}
  if _,e=tx.Exec(ctx,`UPDATE checkout_sessions SET status='pending',provider_session_id=$2,updated_at=now() WHERE id=$1`,cid,remote.ID);e!=nil{return false,e}
  tag,e:=tx.Exec(ctx,`UPDATE jobs SET status='pending',locked_at=NULL,run_at=now()+interval '1 minute',updated_at=now(),payload=CASE WHEN $2='' THEN payload ELSE payload||jsonb_build_object('event',$2::text) END WHERE kind='checkout_reconcile' AND payload->>'checkoutId'=$1 AND status IN ('pending','running')`,cid,event);if e!=nil{return false,e};if tag.RowsAffected()==0{if _,e=tx.Exec(ctx,`INSERT INTO jobs(kind,payload,run_at) VALUES('checkout_reconcile',jsonb_build_object('checkoutId',$1::text,'event',$2::text),now()+interval '1 minute')`,cid,event);e!=nil{return false,e}}
  return false,tx.Commit(ctx)
 }
 if remote.Status!="COMPLETED"{
  if remote.Status!="EXPIRED"&&remote.Status!="CANCELED"{return status=="paid",tx.Commit(ctx)}
  if status=="pending"{if _,e=tx.Exec(ctx,`UPDATE checkout_sessions SET status='expired',provider_session_id=$2,updated_at=now() WHERE id=$1`,cid,remote.ID);e!=nil{return false,e}}
  if event!=""{if _,e=tx.Exec(ctx,`INSERT INTO webhook_events(provider,event_key,event_type) VALUES('xendit',$1,$2) ON CONFLICT(provider,event_key) DO NOTHING`,event+":"+remote.ID,event);e!=nil{return false,e}}
  return true,tx.Commit(ctx)
 }
 if !xendit.ValidPayment(remote.PaymentID)||remote.Net<0||remote.Net>amount{return false,Bad("Invalid provider payment")}
 if event!=""{if _,e=tx.Exec(ctx,`INSERT INTO webhook_events(provider,event_key,event_type) VALUES('xendit',$1,$2) ON CONFLICT(provider,event_key) DO NOTHING`,event+":"+remote.ID,event);e!=nil{return false,e}}
 if status=="paid"&&(paymentStatus=="posted"||paymentStatus=="void"){return true,tx.Commit(ctx)}
 if paymentStatus!="pending"{return false,Conflict("Payment cannot be posted")}
 if _,e=tx.Exec(ctx,`UPDATE checkout_sessions SET status='paid',provider_session_id=$2,provider_payment_id=$3,updated_at=now() WHERE id=$1`,cid,remote.ID,remote.PaymentID);e!=nil{return false,e}
 if _,e=tx.Exec(ctx,`UPDATE payments SET status='posted',recorded_at=now(),updated_at=now(),version=version+1 WHERE id=$1 AND status='pending'`,pid);e!=nil{return false,e}
 if e=recordCommission(ctx,tx,institution,pid,amount,amount-remote.Net,remote.Net,bps,false);e!=nil{return false,e}
 p,e:=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4`,institution,"payer",payer,pid));if e!=nil{return false,e}
 if _,e=tx.Exec(ctx,`INSERT INTO audit_logs(institution_id,actor_id,action,entity_id) VALUES($1,NULL,'payment.xendit_posted',$2)`,institution,pid);e!=nil{return false,e}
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
 var jobID,checkoutID,event string
 e:=s.Auth.DB.QueryRow(ctx,`WITH next AS (SELECT id FROM jobs WHERE kind='checkout_reconcile' AND status IN ('pending','running') AND run_at<=now() ORDER BY priority DESC,run_at FOR UPDATE SKIP LOCKED LIMIT 1) UPDATE jobs j SET status='running',attempts=attempts+1,locked_at=now(),run_at=now()+interval '2 minutes',updated_at=now() FROM next WHERE j.id=next.id RETURNING j.id::text,j.payload->>'checkoutId',COALESCE(j.payload->>'event','')`).Scan(&jobID,&checkoutID,&event)
 if errors.Is(e,pgx.ErrNoRows){return false,nil};if e!=nil{return false,e}
 var status,method,reference,paymentStatus string;var provider *string;var live bool
 e=s.Auth.DB.QueryRow(ctx,`SELECT c.status,c.provider_session_id,c.live_mode,p.method,c.reference_number,p.status FROM checkout_sessions c JOIN payments p ON p.id=c.payment_id WHERE c.id=$1`,checkoutID).Scan(&status,&provider,&live,&method,&reference,&paymentStatus)
 done:=false
 if e==nil{if method!="xendit"||status=="paid"||status=="failed"||paymentStatus!="pending"{done=true}else if provider!=nil&&live==s.Auth.Config.XenditLive{var remote VerifiedCheckout;remote,e=s.GatherCheckout(ctx,*provider,reference);if e==nil{done,e=s.SettleCheckout(ctx,remote,event)}}}else if errors.Is(e,pgx.ErrNoRows){done=true;e=nil}
 next:="pending";if done&&e==nil{next="succeeded"}
 saveCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
 // A deferred completed session has already rescheduled its job to one minute.
 _,saveErr:=s.Auth.DB.Exec(saveCtx,`UPDATE jobs SET status=$2,locked_at=NULL,run_at=now()+interval '10 minutes',updated_at=now() WHERE id=$1 AND status='running'`,jobID,next);if saveErr!=nil{return true,saveErr};return true,e
}
