package ledger

import (
 "context"
 "time"

 "ledgify/backend/internal/auth"
)

type Balance struct {
 PayerID string `json:"payerId"`
 PayerName string `json:"payerName"`
 FeeID string `json:"feeId"`
 FeeName string `json:"feeName"`
 Period
 DueDay int `json:"dueDay"`
 AmountCentavos int64 `json:"amountCentavos"`
 PostedCentavos int64 `json:"postedCentavos"`
 BalanceCentavos int64 `json:"balanceCentavos"`
 Status string `json:"status"`
 Overpaid bool `json:"overpaid"`
}

// A period is explicit for every fee category. Historical payments retain a
// balance row even after the payer or fee becomes inactive or changes program.
const balanceCTE = `WITH posted AS (
 SELECT p.payer_id,p.fee_id,sum(p.amount_centavos)::bigint AS total
 FROM payments p JOIN users u ON u.id=p.payer_id JOIN fees f ON f.id=p.fee_id AND f.institution_id=u.institution_id
 WHERE u.institution_id=$1 AND ($2<>'payer' OR u.id=$3) AND p.period_year=$4 AND p.period_month=$5 AND p.status='posted' AND p.deleted_at IS NULL
 GROUP BY p.payer_id,p.fee_id
), applicable AS (
 SELECT u.id AS payer_id,f.id AS fee_id FROM users u JOIN fees f ON f.institution_id=u.institution_id
 WHERE u.institution_id=$1 AND ($2<>'payer' OR u.id=$3) AND u.role='payer' AND u.status='active' AND u.deleted_at IS NULL
 AND f.status='active' AND f.deleted_at IS NULL AND (f.program='All Levels' OR f.program=u.program)
 UNION SELECT payer_id,fee_id FROM posted
), balances AS (
 SELECT u.id AS payer_id,u.name AS payer_name,f.id AS fee_id,f.name AS fee_name,f.due_day,f.amount_centavos,
 COALESCE(p.total,0)::bigint AS posted_centavos, f.amount_centavos-COALESCE(p.total,0) AS balance_centavos
 FROM applicable a JOIN users u ON u.id=a.payer_id JOIN fees f ON f.id=a.fee_id LEFT JOIN posted p ON p.payer_id=a.payer_id AND p.fee_id=a.fee_id
)`

func(s Service) Balances(ctx context.Context,u auth.User,period Period,page Page)([]Balance,error){
 if e:=Permit(u,"balances.read");e!=nil{return nil,e};if e:=period.Validate();e!=nil{return nil,e};if e:=page.Validate();e!=nil{return nil,e}
 rows,e:=s.Auth.DB.Query(ctx,balanceCTE+` SELECT payer_id::text,payer_name,fee_id::text,fee_name,due_day,amount_centavos,posted_centavos,balance_centavos FROM balances ORDER BY payer_name,fee_name,payer_id,fee_id LIMIT $6 OFFSET $7`,u.InstitutionID,string(u.Role),u.ID,period.Year,period.Month,page.Limit,page.Offset)
 if e!=nil{return nil,e};defer rows.Close();out:=[]Balance{}
 for rows.Next(){b:=Balance{Period:period};if e=rows.Scan(&b.PayerID,&b.PayerName,&b.FeeID,&b.FeeName,&b.DueDay,&b.AmountCentavos,&b.PostedCentavos,&b.BalanceCentavos);e!=nil{return nil,e};b.Status="unpaid";if b.BalanceCentavos<=0{b.Status="paid"}else if b.PostedCentavos>0{b.Status="partial"};b.Overpaid=b.BalanceCentavos<0;out=append(out,b)}
 return out,rows.Err()
}

type Dashboard struct {
 Period
 CollectedCentavos int64 `json:"collectedCentavos"`
 OutstandingCentavos int64 `json:"outstandingCentavos"`
 OverpaidCentavos int64 `json:"overpaidCentavos"`
 UnpaidCount int64 `json:"unpaidCount"`
 PartialCount int64 `json:"partialCount"`
 PaidCount int64 `json:"paidCount"`
 TodayCollectionsCentavos *int64 `json:"todayCollectionsCentavos,omitempty"`
 PlatformBalanceCentavos *int64 `json:"platformBalanceCentavos,omitempty"`
 SchoolBalanceCentavos *int64 `json:"schoolBalanceCentavos,omitempty"`
}
func(s Service) Dashboard(ctx context.Context,u auth.User,period Period)(Dashboard,error){
 d:=Dashboard{Period:period};if e:=Permit(u,"dashboard.read");e!=nil{return d,e};if e:=period.Validate();e!=nil{return d,e}
 e:=s.Auth.DB.QueryRow(ctx,balanceCTE+` SELECT COALESCE(sum(posted_centavos),0)::bigint,COALESCE(sum(GREATEST(balance_centavos,0)),0)::bigint,COALESCE(sum(GREATEST(-balance_centavos,0)),0)::bigint,count(*) FILTER(WHERE posted_centavos=0),count(*) FILTER(WHERE posted_centavos>0 AND balance_centavos>0),count(*) FILTER(WHERE balance_centavos<=0) FROM balances`,u.InstitutionID,string(u.Role),u.ID,period.Year,period.Month).Scan(&d.CollectedCentavos,&d.OutstandingCentavos,&d.OverpaidCentavos,&d.UnpaidCount,&d.PartialCount,&d.PaidCount)
 if e!=nil{return d,e};if u.Role=="payer"{return d,nil}
 var today,platform,school int64
 e=s.Auth.DB.QueryRow(ctx,`SELECT COALESCE(sum(p.amount_centavos),0)::bigint FROM payments p JOIN users m ON m.id=p.payer_id WHERE m.institution_id=$1 AND p.status='posted' AND p.deleted_at IS NULL AND (p.recorded_at AT TIME ZONE 'Asia/Manila')::date=(now() AT TIME ZONE 'Asia/Manila')::date`,u.InstitutionID).Scan(&today);if e!=nil{return d,e};d.TodayCollectionsCentavos=&today
 e=s.Auth.DB.QueryRow(ctx,`SELECT COALESCE(sum(amount_centavos) FILTER(WHERE beneficiary='platform' AND $2='admin'),0)::bigint,COALESCE(sum(amount_centavos) FILTER(WHERE beneficiary='school'),0)::bigint FROM payout_ledger WHERE institution_id=$1`,u.InstitutionID,string(u.Role)).Scan(&platform,&school);if e!=nil{return d,e};d.SchoolBalanceCentavos=&school;if u.Role=="admin"{d.PlatformBalanceCentavos=&platform};return d,nil
}

type AuditEntry struct { ID string `json:"id"`; ActorID *string `json:"actorId"`; Action string `json:"action"`; EntityID *string `json:"entityId"`; CreatedAt time.Time `json:"createdAt"` }
func(s Service) AuditEntries(ctx context.Context,u auth.User,page Page)([]AuditEntry,error){
 if e:=Permit(u,"audit.read");e!=nil{return nil,e};if e:=page.Validate();e!=nil{return nil,e}
 rows,e:=s.Auth.DB.Query(ctx,`SELECT id::text,actor_id::text,action,entity_id::text,created_at FROM audit_logs WHERE institution_id=$1 ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`,u.InstitutionID,page.Limit,page.Offset);if e!=nil{return nil,e};defer rows.Close();out:=[]AuditEntry{};for rows.Next(){var a AuditEntry;if e=rows.Scan(&a.ID,&a.ActorID,&a.Action,&a.EntityID,&a.CreatedAt);e!=nil{return nil,e};out=append(out,a)};return out,rows.Err()
}
