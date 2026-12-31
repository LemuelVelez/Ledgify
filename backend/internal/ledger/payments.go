package ledger

import (
 "context"
 "errors"
 "strings"
 "time"
 "ledgify/backend/internal/auth"
 "github.com/jackc/pgx/v5"
)

type Commission struct { RateBPS int `json:"rateBps"`; GrossCentavos int64 `json:"grossCentavos"`; PayMongoFeeCentavos int64 `json:"paymongoFeeCentavos"`; NetCentavos int64 `json:"netCentavos"`; CommissionCentavos int64 `json:"commissionCentavos"`; SchoolShareCentavos int64 `json:"schoolShareCentavos"` }
type Payment struct {
 ID string `json:"id"`; PayerID string `json:"payerId"`; PayerName string `json:"payerName"`; FeeID string `json:"feeId"`; FeeName string `json:"feeName"`; Period; AmountCentavos int64 `json:"amountCentavos"`; Method string `json:"method"`; Status string `json:"status"`; CollectedByID *string `json:"collectedById"`; ReferenceNo string `json:"referenceNo"`; ClientOpID string `json:"clientOpId"`; RecordedAt time.Time `json:"recordedAt"`; VoidReason *string `json:"voidReason"`; Version int64 `json:"version"`; UpdatedAt time.Time `json:"updatedAt"`; DeletedAt *time.Time `json:"deletedAt"`; Commission *Commission `json:"commission,omitempty"`
}
type CashInput struct { PayerID string `json:"payerId"`; FeeID string `json:"feeId"`; Period; AmountCentavos int64 `json:"amountCentavos"`; ClientOpID string `json:"clientOpId"` }
const paymentCols=`p.id::text,p.payer_id::text,u.name,p.fee_id::text,f.name,p.period_year,p.period_month,p.amount_centavos,p.method,p.status,p.collected_by::text,p.reference_no,p.client_op_id::text,p.recorded_at,p.void_reason,p.version,p.updated_at,p.deleted_at,c.rate_bps,c.gross_centavos,c.paymongo_fee_centavos,c.net_centavos,c.commission_centavos,c.school_share_centavos`
const paymentFrom=` FROM payments p JOIN users u ON u.id=p.payer_id JOIN fees f ON f.id=p.fee_id AND f.institution_id=u.institution_id LEFT JOIN commissions c ON c.payment_id=p.id AND $2<>'payer' WHERE u.institution_id=$1 AND ($2<>'payer' OR p.payer_id=$3) AND p.deleted_at IS NULL `
func scanPayment(row pgx.Row)(Payment,error){
 var p Payment;var rate *int;var gross,fee,net,commission,school *int64
 e:=row.Scan(&p.ID,&p.PayerID,&p.PayerName,&p.FeeID,&p.FeeName,&p.Year,&p.Month,&p.AmountCentavos,&p.Method,&p.Status,&p.CollectedByID,&p.ReferenceNo,&p.ClientOpID,&p.RecordedAt,&p.VoidReason,&p.Version,&p.UpdatedAt,&p.DeletedAt,&rate,&gross,&fee,&net,&commission,&school)
 if e==nil&&rate!=nil{p.Commission=&Commission{*rate,*gross,*fee,*net,*commission,*school}};return p,e
}
func(s Service) Payments(ctx context.Context,u auth.User,page Page)([]Payment,error){
 if e:=Permit(u,"payments.read");e!=nil{return nil,e};if e:=page.Validate();e!=nil{return nil,e}
 rows,e:=s.Auth.DB.Query(ctx,`SELECT `+paymentCols+paymentFrom+` ORDER BY p.recorded_at DESC,p.id LIMIT $4 OFFSET $5`,u.InstitutionID,string(u.Role),u.ID,page.Limit,page.Offset);if e!=nil{return nil,e};defer rows.Close();out:=[]Payment{};for rows.Next(){p,e:=scanPayment(rows);if e!=nil{return nil,e};out=append(out,p)};return out,rows.Err()
}
func(s Service) Payment(ctx context.Context,u auth.User,id string)(Payment,error){if e:=Permit(u,"payments.read");e!=nil{return Payment{},e};if e:=requireID(id);e!=nil{return Payment{},e};p,e:=scanPayment(s.Auth.DB.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4`,u.InstitutionID,string(u.Role),u.ID,id));return p,Translate(e)}
func(s Service) RecordCash(ctx context.Context,u auth.User,session string,in CashInput)(p Payment,err error){
 return s.RecordCashWithID(ctx,u,session,"",time.Time{},in)
}
func(s Service) RecordCashWithID(ctx context.Context,u auth.User,session,entityID string,occurredAt time.Time,in CashInput)(p Payment,err error){
 if entityID!=""{if err=requireID(entityID);err!=nil{return}}
 if occurredAt.IsZero(){occurredAt=time.Now().UTC()}
 if occurredAt.Year()<1900||occurredAt.After(time.Now().Add(5*time.Minute)){return p,Bad("Invalid cash payment occurrence time")}
 for _,id:=range []string{in.PayerID,in.FeeID,in.ClientOpID}{if err=requireID(id);err!=nil{return}};if err=in.Period.Validate();err!=nil{return};if !ValidAmount(in.AmountCentavos){return p,Bad("Invalid payment amount")}
 err=s.write(ctx,u,session,"payments.cash",func(tx pgx.Tx)error{
 existing,e:=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.client_op_id=$4`,u.InstitutionID,string(u.Role),u.ID,in.ClientOpID));if e==nil{
  if existing.CollectedByID==nil||*existing.CollectedByID!=u.ID||existing.Method!="cash"||existing.PayerID!=in.PayerID||existing.FeeID!=in.FeeID||existing.Period!=in.Period||existing.AmountCentavos!=in.AmountCentavos||(entityID!=""&&existing.ID!=entityID){return Conflict("Idempotency key already used for another payment")};p=existing;return nil
 };if !errors.Is(e,pgx.ErrNoRows){return e}
 var feeAmount int64
 e=tx.QueryRow(ctx,`SELECT f.amount_centavos FROM fees f JOIN users m ON m.id=$2 AND m.institution_id=f.institution_id WHERE f.id=$1 AND f.institution_id=$3 AND f.status='active' AND f.deleted_at IS NULL AND m.role='payer' AND m.status='active' AND m.deleted_at IS NULL AND (f.program='All Levels' OR f.program=m.program) FOR UPDATE OF f,m`,in.FeeID,in.PayerID,u.InstitutionID).Scan(&feeAmount);if e!=nil{return e}
 var id string;e=tx.QueryRow(ctx,`WITH generated AS (SELECT COALESCE(NULLIF($8,'')::uuid,gen_random_uuid()) AS id) INSERT INTO payments(id,payer_id,fee_id,period_year,period_month,amount_centavos,method,status,collected_by,reference_no,client_op_id,recorded_at) SELECT id,$1,$2,$3,$4,$5,'cash','posted',$6,'LDG-'||upper(replace(id::text,'-','')),$7,$9 FROM generated RETURNING id::text`,in.PayerID,in.FeeID,in.Year,in.Month,in.AmountCentavos,u.ID,in.ClientOpID,entityID,occurredAt.UTC()).Scan(&id);if e!=nil{return e}
 if s.Auth.Config.CommissionAppliesToCash {if e=recordCommission(ctx,tx,u.InstitutionID,id,in.AmountCentavos,0,in.AmountCentavos,s.Auth.Config.CommissionBPS,true);e!=nil{return e}}
 p,e=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4`,u.InstitutionID,string(u.Role),u.ID,id));if e!=nil{return e}
 var total int64;e=tx.QueryRow(ctx,`SELECT COALESCE(sum(amount_centavos),0)::bigint FROM payments WHERE payer_id=$1 AND fee_id=$2 AND period_year=$3 AND period_month=$4 AND status='posted' AND deleted_at IS NULL`,in.PayerID,in.FeeID,in.Year,in.Month).Scan(&total);if e!=nil{return e}
 if total>feeAmount{if e=Audit(ctx,tx,u,"payment.overpayment",p.ID);e!=nil{return e}}
 if e=paymentChanged(ctx,tx,u,p,"payment.cash_recorded");e!=nil{return e};return queuePaymentNotice(ctx,tx,p.ID,"payment_receipt")});return
}
func(s Service) VoidPayment(ctx context.Context,u auth.User,session,id,reason string)(p Payment,err error){
 if err=requireID(id);err!=nil{return};reason=strings.TrimSpace(reason);if !validText(reason,500){return p,Bad("A void reason of 1 to 500 bytes is required")}
 err=s.write(ctx,u,session,"payments.void",func(tx pgx.Tx)error{
 old,e:=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4 FOR UPDATE OF p`,u.InstitutionID,string(u.Role),u.ID,id));if e!=nil{return e}
 if old.Status=="void"{if old.VoidReason!=nil&&*old.VoidReason==reason{p=old;return nil};return Conflict("Payment already voided")};if old.Status!="posted"{return Conflict("Only posted payments can be voided")}
 // Accounting reversal only. A provider refund is a separate operation.
 if _,e=tx.Exec(ctx,`UPDATE payments SET status='void',void_reason=$2,version=version+1,updated_at=now() WHERE id=$1`,id,reason);e!=nil{return e}
 if _,e=tx.Exec(ctx,`INSERT INTO payout_ledger(institution_id,beneficiary,entry_type,amount_centavos,payment_id) SELECT institution_id,beneficiary,'adjustment',-amount_centavos,payment_id FROM payout_ledger WHERE payment_id=$1 AND institution_id=$2 AND entry_type IN ('credit','adjustment')`,id,u.InstitutionID);e!=nil{return e}
 p,e=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4`,u.InstitutionID,string(u.Role),u.ID,id));if e!=nil{return e};if e=paymentChanged(ctx,tx,u,p,"payment.voided");e!=nil{return e};return queuePaymentNotice(ctx,tx,p.ID,"payment_voided")});return
}
func paymentChanged(ctx context.Context,tx pgx.Tx,u auth.User,p Payment,action string)error{
 return Audit(ctx,tx,u,action,p.ID)
}
func queuePaymentNotice(ctx context.Context,tx pgx.Tx,id,kind string)error{_,e:=tx.Exec(ctx,`INSERT INTO jobs(kind,payload) VALUES($1,jsonb_build_object('paymentId',$2::text))`,kind,id);return e}
