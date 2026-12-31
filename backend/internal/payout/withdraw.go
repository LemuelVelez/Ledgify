package payout

import (
 "context"
 "encoding/json"
 "errors"
 "log/slog"
 "strings"
 "regexp"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/otp"
 "ledgify/backend/internal/xendit"
 "ledgify/backend/internal/rbac"
 "ledgify/backend/internal/sms"
 "github.com/jackc/pgx/v5"
)
type Payout struct {
 ID string `json:"id"`; Beneficiary string `json:"beneficiary"`; AccountID string `json:"accountId"`; RequestedBy string `json:"requestedBy"`; ClientOpID string `json:"clientOpId"`; Reference string `json:"referenceNumber"`; TransferID string `json:"providerTransferId,omitempty"`; BatchID string `json:"providerBatchId,omitempty"`; Provider string `json:"provider"`; Amount int64 `json:"amountCentavos"`; Fee int64 `json:"transferFeeCentavos"`; ActualFee *int64 `json:"actualFeeCentavos,omitempty"`; Receive int64 `json:"receiveCentavos"`; Status string `json:"status"`; Failure string `json:"failureCode,omitempty"`; CreatedAt time.Time `json:"createdAt"`; UpdatedAt time.Time `json:"updatedAt"`; LastFour string `json:"lastFour"`; InstitutionName string `json:"institutionName"`; institution string; started *time.Time
}
const payoutFields=`p.id::text,p.institution_id::text,p.beneficiary,p.account_id::text,p.requested_by::text,p.client_op_id::text,p.reference_number,COALESCE(p.provider_transfer_id,''),COALESCE(p.provider_batch_id,''),p.provider,p.amount_centavos,p.transfer_fee_centavos,p.actual_fee_centavos,p.status,COALESCE(p.failure_code,''),p.created_at,p.updated_at,p.submission_started_at,a.account_last_four,a.institution_name`
const payoutJoin=` FROM payouts p JOIN payout_accounts a ON a.id=p.account_id AND a.institution_id=p.institution_id `
func scanPayout(r pgx.Row)(Payout,error){var p Payout;e:=r.Scan(&p.ID,&p.institution,&p.Beneficiary,&p.AccountID,&p.RequestedBy,&p.ClientOpID,&p.Reference,&p.TransferID,&p.BatchID,&p.Provider,&p.Amount,&p.Fee,&p.ActualFee,&p.Status,&p.Failure,&p.CreatedAt,&p.UpdatedAt,&p.started,&p.LastFour,&p.InstitutionName);p.Receive=p.Amount-p.Fee;return p,e}
func byID(ctx context.Context,q queryer,id string)(Payout,error){return scanPayout(q.QueryRow(ctx,`SELECT `+payoutFields+payoutJoin+`WHERE p.id=$1`,id))}
func byOp(ctx context.Context,q queryer,u auth.User,key string)(Payout,error){return scanPayout(q.QueryRow(ctx,`SELECT `+payoutFields+payoutJoin+`WHERE p.client_op_id=$1 AND p.institution_id=$2 AND p.requested_by=$3`,key,u.InstitutionID,u.ID))}
func balance(ctx context.Context,q queryer,inst,b string)(int64,error){var amount int64;e:=q.QueryRow(ctx,`SELECT COALESCE(sum(amount_centavos),0)::bigint FROM payout_ledger WHERE institution_id=$1 AND beneficiary=$2`,inst,b).Scan(&amount);return amount,e}
type Balance struct{Beneficiary string `json:"beneficiary"`; Available int64 `json:"availableCentavos"`; CanWithdraw bool `json:"canWithdraw"`}
type Summary struct{Balances []Balance `json:"balances"`; Fee int64 `json:"transferFeeCentavos"`; Enabled bool `json:"enabled"`; DisabledReason string `json:"disabledReason,omitempty"`}
func(s Service) Summary(ctx context.Context,u auth.User)(Summary,error){out:=Summary{Balances:[]Balance{},Fee:s.Auth.Config.TransferFee,Enabled:s.enabled()==nil};if e:=ledger.Permit(u,"payouts.read");e!=nil{return out,e};if !out.Enabled{out.DisabledReason="Xendit payouts are disabled by configuration"};own,_:=rbac.PayoutBeneficiary(u.Role);for _,b:=range []string{"platform","school"}{if !canRead(u,b){continue};v,e:=balance(ctx,s.Auth.DB,u.InstitutionID,b);if e!=nil{return out,e};out.Balances=append(out.Balances,Balance{b,v,out.Enabled&&own==b&&v>out.Fee})};return out,nil}
func(s Service) List(ctx context.Context,u auth.User,page ledger.Page)([]Payout,error){if e:=ledger.Permit(u,"payouts.read");e!=nil{return nil,e};if e:=page.Validate();e!=nil{return nil,e};rows,e:=s.Auth.DB.Query(ctx,`SELECT `+payoutFields+payoutJoin+`WHERE p.institution_id=$1 AND ($2='admin' OR p.beneficiary='school') ORDER BY p.created_at DESC,p.id DESC LIMIT $3 OFFSET $4`,u.InstitutionID,u.Role,page.Limit,page.Offset);if e!=nil{return nil,e};defer rows.Close();out:=[]Payout{};for rows.Next(){p,e:=scanPayout(rows);if e!=nil{return nil,e};out=append(out,p)};return out,rows.Err()}
type PrepareInput struct{Amount int64 `json:"amountCentavos"`; ClientOpID string `json:"clientOpId"`; Password string `json:"password"`; Channel string `json:"channel"`}
type PrepareResult struct{otp.Challenge; Amount int64 `json:"amountCentavos"`; Fee int64 `json:"transferFeeCentavos"`; Receive int64 `json:"receiveCentavos"`; Provider string `json:"provider"`; Account Account `json:"account"`; ClientOpID string `json:"clientOpId"`}
type withdrawal struct{Key,Provider string}
func(s Service) Prepare(ctx context.Context,u auth.User,session string,in PrepareInput)(PrepareResult,error){
 var out PrepareResult;b,ok:=rbac.PayoutBeneficiary(u.Role);if !ok||ledger.Permit(u,"payouts.write")!=nil{return out,ledger.Forbidden()};if e:=s.enabled();e!=nil{return out,e};fee:=s.Auth.Config.TransferFee
 if !ledger.ValidID(in.ClientOpID)||!ledger.ValidAmount(in.Amount)||in.Amount<=fee{return out,ledger.Bad("Invalid payout amount or operation ID")};if in.Amount>1000000000{return out,ledger.Bad("Maximum withdrawal is PHP 10,000,000")}
 if _,e:=byOp(ctx,s.Auth.DB,u,in.ClientOpID);e==nil{return out,ledger.Conflict("Operation already exists; open payout history")}else if !errors.Is(e,pgx.ErrNoRows){return out,e}
 a,e:=account(ctx,s.Auth.DB,u.InstitutionID,b,"active");if errors.Is(e,pgx.ErrNoRows){return out,ledger.Conflict("Set an approved payout account first")};if e!=nil{return out,e};available,e:=balance(ctx,s.Auth.DB,u.InstitutionID,b);if e!=nil{return out,e};if available<in.Amount{return out,ledger.Conflict("Insufficient available balance")}
 institutions,e:=s.client().AvailableInstitutions(ctx);if e!=nil{return out,unavailable()};if e=validateReceive(institutions,a.ChannelCode,in.Amount-fee);e!=nil{return out,e}
 raw,e:=json.Marshal(withdrawal{in.ClientOpID,"xendit"});if e!=nil{return out,e};challenge,e:=s.codes().Prepare(ctx,u,session,in.Password,in.Channel,otp.Binding{Action:"payout",Beneficiary:b,Amount:in.Amount,Fee:fee,AccountID:a.ID,AccountVersion:a.Version,Destination:a.InstitutionName+" ("+a.ChannelCode+") ending "+a.LastFour,Payload:raw});if e!=nil{return out,e};return PrepareResult{challenge,in.Amount,fee,in.Amount-fee,"xendit",a,in.ClientOpID},nil
}
func validateReceive(institutions []xendit.Institution,code string,receive int64)error{
 for _,i:=range institutions{if i.ChannelCode!=code||!i.Selectable{continue};if receive<i.MinCentavos{return ledger.Bad("Amount to receive must be at least "+sms.Money(i.MinCentavos))};if receive>i.MaxCentavos{return ledger.Bad("Amount to receive must not exceed "+sms.Money(i.MaxCentavos))};if receive%i.IncrementCentavos!=0{return ledger.Bad("Amount to receive must be a multiple of "+sms.Money(i.IncrementCentavos))};return nil};return ledger.Bad("Destination channel is not supported")
}
func(s Service) Confirm(ctx context.Context,u auth.User,session,key,challenge,code string)(Payout,error){
 var out Payout;b,ok:=rbac.PayoutBeneficiary(u.Role);if !ok||ledger.Permit(u,"payouts.write")!=nil{return out,ledger.Forbidden()};if !ledger.ValidID(key){return out,ledger.Bad("Invalid operation ID")};if existing,e:=byOp(ctx,s.Auth.DB,u,key);e==nil{if existing.Beneficiary!=b{return out,ledger.Forbidden()};return existing,nil}else if !errors.Is(e,pgx.ErrNoRows){return out,e};if e:=s.enabled();e!=nil{return out,e}
 institutions,e:=s.client().AvailableInstitutions(ctx);if e!=nil{return out,unavailable()};e=s.codes().Confirm(ctx,u,session,challenge,code,func(tx pgx.Tx,bind otp.Binding)error{
  if bind.Action!="payout"||bind.Beneficiary!=b||bind.Fee!=s.Auth.Config.TransferFee{return ledger.Forbidden()};var p withdrawal;if e:=json.Unmarshal(bind.Payload,&p);e!=nil{return e};if p.Key!=key||p.Provider!="xendit"{return ledger.Bad("Confirmation does not match operation")}
  // LockActor already holds the institution row; all ledger writers use it.
  if _,e:=tx.Exec(ctx,`SELECT pg_advisory_xact_lock(hashtextextended($1::text,0))`,"payout:"+u.InstitutionID+":"+b);e!=nil{return e};a,e:=account(ctx,tx,u.InstitutionID,b,"active");if e!=nil{return ledger.Translate(e)};if a.ID!=bind.AccountID||a.Version!=bind.AccountVersion{return ledger.Conflict("Payout destination changed. Request a new code")};if e=validateReceive(institutions,a.ChannelCode,bind.Amount-bind.Fee);e!=nil{return e};v,e:=balance(ctx,tx,u.InstitutionID,b);if e!=nil{return e};if v<bind.Amount{return ledger.Conflict("Insufficient available balance")}
  var id string;if e=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&id);e!=nil{return e};reference:="LED-"+id
  if _,e=tx.Exec(ctx,`INSERT INTO payouts(id,institution_id,beneficiary,account_id,requested_by,client_op_id,reference_number,provider,amount_centavos,transfer_fee_centavos) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,id,u.InstitutionID,b,a.ID,u.ID,key,reference,p.Provider,bind.Amount,bind.Fee);e!=nil{return e}
  if _,e=tx.Exec(ctx,`INSERT INTO payout_ledger(institution_id,beneficiary,entry_type,amount_centavos,payout_id) VALUES($1,$2,'hold',$3,$4)`,u.InstitutionID,b,-bind.Amount,id);e!=nil{return e};if e=ledger.Audit(ctx,tx,u,"payout.requested",id);e!=nil{return e};out,e=byID(ctx,tx,id);return e
 });if e!=nil{if existing,err:=byOp(ctx,s.Auth.DB,u,key);err==nil&&existing.Beneficiary==b{return existing,nil};return out,e}
 // Once the OTP and hold commit, the provider call is independent of a lost
 // client connection. A bounded context prevents indefinite request work.
 work,cancel:=context.WithTimeout(context.Background(),27*time.Second);defer cancel();s.submit(work,out);fresh,e:=byID(work,s.Auth.DB,out.ID);if e==nil{return fresh,nil};return out,nil
}
func(s Service) destination(ctx context.Context,p Payout)(xendit.Destination,error){a,e:=scanAccount(s.Auth.DB.QueryRow(ctx,`SELECT `+accountFields+` FROM payout_accounts WHERE id=$1 AND institution_id=$2 AND beneficiary=$3`,p.AccountID,p.institution,p.Beneficiary));if e!=nil{return xendit.Destination{},e};n,e:=cryptox.Open(s.Auth.Config.DataKey,a.number,"payout_accounts:"+a.ID+":number");return xendit.Destination{Number:n,Name:a.Name,ChannelCode:a.ChannelCode},e}
func(s Service) submit(ctx context.Context,p Payout){
 // No worker ever re-submits. Claim is committed before the network request.
 tag,e:=s.Auth.DB.Exec(ctx,`UPDATE payouts SET submission_started_at=now(),updated_at=now() WHERE id=$1 AND provider='xendit' AND status='pending' AND submission_started_at IS NULL`,p.ID);if e!=nil||tag.RowsAffected()!=1{return}
 dest,e:=s.destination(ctx,p);if e!=nil{s.localFailure(p,"destination_unavailable");return}
 if s.Auth.Config.XenditLive{available,e:=s.client().Balance(ctx);if e!=nil{s.localFailure(p,"wallet_unavailable");return};if available<p.Amount{s.localFailure(p,"funds_not_settled");return}}
 t,e:=s.client().CreatePayout(ctx,p.Reference,dest,p.Receive,"Ledgify "+p.Beneficiary+" payout",map[string]string{"payout_id":p.ID});if e!=nil{if xendit.DefinitiveRejection(e){s.localFailure(p,"provider_rejected")}else{s.markUnknown(p.ID)};return}
 if e=s.applyTransfer(ctx,p,t);e!=nil{s.markUnknown(p.ID)}
}
func(s Service) markUnknown(id string){ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();_,_=s.Auth.DB.Exec(ctx,`UPDATE payouts SET failure_code='reconciliation_required',updated_at=now() WHERE id=$1 AND status='pending'`,id)}
func(s Service) localFailure(p Payout,reason string){ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();if e:=s.finish(ctx,p,"failed",reason,"","",nil,false);e!=nil{s.markUnknown(p.ID)}}
var maskedAccount=regexp.MustCompile(`^[0-9*Xx• -]+$`)
func(s Service) applyTransfer(ctx context.Context,p Payout,t xendit.Payout)error{
 dest,e:=s.destination(ctx,p);if e!=nil{return e};if p.Provider!="xendit"||!xendit.ValidPayout(t.ID)||t.Reference!=p.Reference||t.Currency!="PHP"||t.Amount==nil||int64(*t.Amount)!=p.Receive||t.ChannelCode!=dest.ChannelCode||(p.TransferID!=""&&p.TransferID!=t.ID){return errors.New("provider payout does not match")}
 if number:=t.Properties.Number;number!=""&&number!=dest.Number{if !maskedAccount.MatchString(number)||!strings.ContainsAny(number,"*Xx•"){return errors.New("provider payout account does not match")}}
 status,reason:="","";var fee *int64
 switch t.Status{case "ACCEPTED","REQUESTED":status="pending";case "FAILED","CANCELLED":status="failed";reason="provider_failed";case "REVERSED":status="failed";reason="provider_reversed";case "SUCCEEDED":status="succeeded";row,e:=s.client().Transaction(ctx,t.ID,"DISBURSEMENT");if e==nil&&row.Status=="SUCCESS"&&row.Currency=="PHP"&&row.Cashflow=="MONEY_OUT"&&row.Amount!=nil&&int64(*row.Amount)==p.Receive&&(row.Fee.Status=="COMPLETED"||row.Fee.Status=="NOT_APPLICABLE"){if n,e:=row.Fee.Total();e==nil{fee=&n}};if fee==nil{slog.Warn("payout completed without verified provider fee")};default:return nil}
 saveCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();return s.finish(saveCtx,p,status,reason,t.ID,"",fee,true)
}
func(s Service) finish(ctx context.Context,p Payout,status,reason,transfer,batch string,fee *int64,verified bool)error{
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background());if _,e=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR NO KEY UPDATE`,p.institution);e!=nil{return e};current,e:=byID(ctx,tx,p.ID);if e!=nil{return e};if current.Provider!="xendit"{return ledger.Conflict("Legacy payout must be resolved manually")};if current.Status=="succeeded"&&verified&&reason=="provider_reversed"&&current.TransferID==transfer{
  if _,e=tx.Exec(ctx,`UPDATE payouts SET status='failed',failure_code='provider_reversed',updated_at=now() WHERE id=$1 AND status='succeeded'`,p.ID);e!=nil{return e};if _,e=tx.Exec(ctx,`INSERT INTO payout_ledger(institution_id,beneficiary,entry_type,amount_centavos,payout_id) VALUES($1,$2,'release',$3,$4) ON CONFLICT DO NOTHING`,p.institution,p.Beneficiary,p.Receive,p.ID);e!=nil{return e};if _,e=tx.Exec(ctx,`INSERT INTO audit_logs(institution_id,actor_id,action,entity_id) VALUES($1,$2,'payout.reversed',$3)`,p.institution,p.RequestedBy,p.ID);e!=nil{return e};if e=s.notice(ctx,tx,p.institution,p.RequestedBy,"payout","Ledgify: Payout "+p.Reference+" reversed. Amount returned: "+sms.Money(p.Receive)+".");e!=nil{return e};return tx.Commit(ctx)
 };if current.Status!="pending"{return nil};if current.TransferID!=""&&(!verified||current.TransferID!=transfer){return ledger.Conflict("Transfer already submitted")};if current.BatchID!=""&&current.BatchID!=batch{return ledger.Conflict("Batch mismatch")}
 if _,e=tx.Exec(ctx,`UPDATE payouts SET status=$2,failure_code=NULLIF($3,''),provider_transfer_id=COALESCE(NULLIF($4,''),provider_transfer_id),provider_batch_id=COALESCE(NULLIF($5,''),provider_batch_id),actual_fee_centavos=$6,updated_at=now() WHERE id=$1`,p.ID,status,reason,transfer,batch,fee);e!=nil{return e}
 if status=="pending"{return tx.Commit(ctx)}
 if status=="failed"{if _,e=tx.Exec(ctx,`INSERT INTO payout_ledger(institution_id,beneficiary,entry_type,amount_centavos,payout_id) VALUES($1,$2,'release',$3,$4) ON CONFLICT DO NOTHING`,p.institution,p.Beneficiary,p.Amount,p.ID);e!=nil{return e}}
 // Keep the user-reviewed transfer amount fixed; reconcile the actual provider
 // fee against the reserved fee in the same ledger (including free transfers).
 if status=="succeeded"&&fee!=nil&&*fee!=p.Fee{if _,e=tx.Exec(ctx,`INSERT INTO payout_ledger(institution_id,beneficiary,entry_type,amount_centavos,payout_id) VALUES($1,$2,'adjustment',$3,$4)`,p.institution,p.Beneficiary,p.Fee-*fee,p.ID);e!=nil{return e}}
 if _,e=tx.Exec(ctx,`INSERT INTO audit_logs(institution_id,actor_id,action,entity_id) VALUES($1,$2,$3,$4)`,p.institution,p.RequestedBy,"payout."+status,p.ID);e!=nil{return e}
 if e=s.notice(ctx,tx,p.institution,p.RequestedBy,"payout","Ledgify: Payout "+p.Reference+" "+status+". Amount to receive: "+sms.Money(p.Receive)+". Account ending "+p.LastFour+".");e!=nil{return e};return tx.Commit(ctx)
}
func(s Service) Callback(ctx context.Context,reference,id string)error{
 p,e:=scanPayout(s.Auth.DB.QueryRow(ctx,`SELECT `+payoutFields+payoutJoin+`WHERE p.reference_number=$1 AND p.provider='xendit'`,reference));if errors.Is(e,pgx.ErrNoRows){return nil};if e!=nil{return e};if p.Status=="failed"{return nil};if p.started==nil{return ledger.Conflict("Payout has not been submitted")};if !xendit.ValidPayout(id)||p.TransferID!=""&&p.TransferID!=id{return ledger.Bad("Invalid payout ID")};t,e:=s.client().RetrievePayout(ctx,id);if e!=nil{return unavailable()};return s.applyTransfer(ctx,p,t)
}
func(s Service) Run(ctx context.Context){ticker:=time.NewTicker(time.Minute);defer ticker.Stop();for{if e:=s.reconcile(ctx);e!=nil&&ctx.Err()==nil{slog.Warn("payout reconciliation deferred")};select{case <-ctx.Done():return;case <-ticker.C:}}}
// reconcileOne only reads the provider. It never resends a payout or releases
// a hold because a lookup did not find a transfer.
func(s Service) reconcileOne(ctx context.Context,p Payout)error{
 if p.Provider!="xendit"||p.Status!="pending"{return nil}
 if p.started==nil{return errors.New("submission not confirmed")}
 var t xendit.Payout;var e error
 if p.TransferID!=""{t,e=s.client().RetrievePayout(ctx,p.TransferID)}else{t,e=s.client().FindPayoutByReference(ctx,p.Reference)}
 if e!=nil{return e};return s.applyTransfer(ctx,p,t)
}
// ReconcilePayout permits staff to refresh the accounting of a payout they
// can already read. The caller cannot provide an ID, amount or status from
// Xendit, and this endpoint cannot initiate a transfer.
func(s Service) ReconcilePayout(ctx context.Context,u auth.User,id string)(Payout,error){
 if !ledger.ValidID(id){return Payout{},ledger.Bad("Invalid payout ID")}
 p,e:=scanPayout(s.Auth.DB.QueryRow(ctx,`SELECT `+payoutFields+payoutJoin+`WHERE p.id=$1 AND p.institution_id=$2 AND ($3='admin' OR p.beneficiary='school')`,id,u.InstitutionID,u.Role));if e!=nil{return p,ledger.Translate(e)}
 if !canRead(u,p.Beneficiary){return Payout{},ledger.Forbidden()}
 if p.Provider!="xendit"{return p,ledger.Conflict("Legacy payout must be resolved manually")};if p.Status!="pending"{return p,nil}
 if p.started==nil||time.Since(*p.started)<time.Minute{return p,ledger.Conflict("Submission is not yet confirmed. Check again later; do not resend.")}
 if e=s.reconcileOne(ctx,p);e!=nil{s.markUnknown(p.ID);return p,&ledger.Error{Status:503,Code:"reconciliation_required",Message:"Transfer is not yet verifiable. The balance hold remains; contact Xendit using the payout reference if it persists."}}
 return byID(ctx,s.Auth.DB,p.ID)
}
func(s Service) reconcile(ctx context.Context)error{
 rows,e:=s.Auth.DB.Query(ctx,`SELECT `+payoutFields+payoutJoin+`WHERE p.provider='xendit' AND p.status='pending' AND p.updated_at<now()-interval '1 minute' ORDER BY p.updated_at,p.id LIMIT 50`);if e!=nil{return e};var batch []Payout;for rows.Next(){p,e:=scanPayout(rows);if e!=nil{rows.Close();return e};batch=append(batch,p)};e=rows.Err();rows.Close();if e!=nil{return e};for _,p:=range batch{if ctx.Err()!=nil{return ctx.Err()};work,cancel:=context.WithTimeout(ctx,25*time.Second);e:=s.reconcileOne(work,p);cancel();if e!=nil{s.markUnknown(p.ID)}};return nil
}
