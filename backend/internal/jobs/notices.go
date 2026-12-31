package jobs

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "strings"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/mail"
 "ledgify/backend/internal/push"
 "ledgify/backend/internal/sms"
 "github.com/jackc/pgx/v5"
)

func(s Service) expand(ctx context.Context,j job)error{
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background());if e=s.lockJob(ctx,tx,j);e!=nil{return e}
 switch j.Kind{
 case "payment_receipt","payment_voided":
  var p struct{PaymentID string `json:"paymentId"`};if json.Unmarshal(j.Payload,&p)!=nil||!ledger.ValidID(p.PaymentID){if e=finish(ctx,tx,j,failed());e!=nil{return e};return tx.Commit(ctx)}
  var m sms.Message;var phone []byte;var amount int64;var reference,status string;var opted bool
  e=tx.QueryRow(ctx,`SELECT u.institution_id::text,u.id::text,u.phone,u.sms_opt_in,p.amount_centavos,p.reference_no,p.status FROM payments p JOIN users u ON u.id=p.payer_id WHERE p.id=$1 AND u.deleted_at IS NULL AND u.status='active'`,p.PaymentID).Scan(&m.InstitutionID,&m.UserID,&phone,&opted,&amount,&reference,&status)
  if e!=nil&&!errors.Is(e,pgx.ErrNoRows){return e}
  if e==nil{
   mPush:=push.Message{UserID:m.UserID,Kind:j.Kind,Route:"/payment-receipt",EntityID:p.PaymentID}
   if j.Kind=="payment_receipt"&&status=="posted"{mPush.Title="Payment received";mPush.Body=fmt.Sprintf("Your payment was recorded. Ref: %s.",reference)}else if j.Kind=="payment_voided"&&status=="void"{mPush.Title="Payment voided";mPush.Body=fmt.Sprintf("A payment was voided. Ref: %s.",reference)}
   if mPush.Title!=""{if e=push.Queue(ctx,tx,s.Auth.Config,mPush);e!=nil{return e}}
  }
  if e==nil&&opted&&len(phone)>0{
   m.Recipient,e=cryptox.Open(s.Auth.Config.DataKey,phone,"users:"+m.UserID+":phone");if e!=nil{return e}
   if j.Kind=="payment_receipt"&&status=="posted"{m.Kind="receipt";m.Body=fmt.Sprintf("Ledgify: Payment of %s received. Ref: %s.",sms.Money(amount),reference)}else if j.Kind=="payment_voided"&&status=="void"{m.Kind="void";m.Body=fmt.Sprintf("Ledgify: Payment of %s was voided. Ref: %s. Contact the school for details.",sms.Money(amount),reference)}
   if m.Kind!=""{if _,e=sms.Queue(ctx,tx,s.Auth.Config,m);e!=nil{return e}}
  }
 case "contact_changed":
  var p struct{UserID string `json:"userId"`;Email,Phone []byte};if json.Unmarshal(j.Payload,&p)!=nil||!ledger.ValidID(p.UserID){if e=finish(ctx,tx,j,failed());e!=nil{return e};return tx.Commit(ctx)}
  var institution string;e=tx.QueryRow(ctx,`SELECT institution_id::text FROM users WHERE id=$1`,p.UserID).Scan(&institution);if e!=nil{return e}
  email,e:=cryptox.Open(s.Auth.Config.DataKey,p.Email,"jobs:"+j.ID+":email");if e!=nil{return e};phone,e:=cryptox.Open(s.Auth.Config.DataKey,p.Phone,"jobs:"+j.ID+":phone");if e!=nil{return e}
  text:="Ledgify: Your account contact details were changed. If you did not authorize this, contact the school immediately."
  if phone!=""{if _,e=sms.Queue(ctx,tx,s.Auth.Config,sms.Message{InstitutionID:institution,UserID:p.UserID,Kind:"security",Recipient:phone,Body:text,ContactSnapshot:true});e!=nil{return e}}
  if e=mail.Queue(ctx,tx,s.Auth.Config,email,"Ledgify security notice",text,"",nil,50);e!=nil{return e}
 }
 if e=finish(ctx,tx,j,done());e!=nil{return e};return tx.Commit(ctx)
}

type ReminderInput struct { PayerID string `json:"payerId"`; FeeID string `json:"feeId"`; ledger.Period }
type ReminderResult struct{ SMSID string `json:"smsId"`; ScheduledAt time.Time `json:"scheduledAt"` }
func(s Service) ManualReminder(ctx context.Context,u auth.User,session string,in ReminderInput)(ReminderResult,error){
 var result ReminderResult
 if e:=ledger.Permit(u,"sms.send");e!=nil{return result,e};if !ledger.ValidID(in.PayerID)||!ledger.ValidID(in.FeeID){return result,ledger.Bad("Invalid payer or fee")};if e:=in.Period.Validate();e!=nil{return result,e}
 tx,e:=ledger.BeginTransaction(ctx,s.Auth.DB);if e!=nil{return result,e};defer tx.Rollback(context.Background())
 if _,e=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR NO KEY UPDATE`,u.InstitutionID);e!=nil{return result,e}
 var allowed bool;e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM users u JOIN sessions se ON se.user_id=u.id WHERE u.id=$1 AND u.institution_id=$2 AND u.role IN ('admin','bursar') AND u.status='active' AND u.deleted_at IS NULL AND NOT u.must_change_password AND se.id=$3 AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now())`,u.ID,u.InstitutionID,session).Scan(&allowed);if e!=nil{return result,e};if !allowed{return result,ledger.Forbidden()}
 var phone []byte;var name string;var balance int64
 e=tx.QueryRow(ctx,`SELECT u.phone,f.name,(f.amount_centavos-COALESCE((SELECT sum(p.amount_centavos) FROM payments p WHERE p.payer_id=u.id AND p.fee_id=f.id AND p.period_year=$4 AND p.period_month=$5 AND p.status='posted'),0))::bigint FROM users u JOIN fees f ON f.institution_id=u.institution_id WHERE u.institution_id=$1 AND u.id=$2 AND f.id=$3 AND u.role='payer' AND u.status='active' AND u.deleted_at IS NULL AND u.sms_opt_in AND u.phone IS NOT NULL AND f.status='active' AND f.deleted_at IS NULL AND (f.program='All Levels' OR f.program=u.program)`,u.InstitutionID,in.PayerID,in.FeeID,in.Year,in.Month).Scan(&phone,&name,&balance)
 if errors.Is(e,pgx.ErrNoRows){return result,ledger.Bad("No eligible opted-in payer and fee")};if e!=nil{return result,e};if balance<=0{return result,ledger.Conflict("No balance is due")}
 // Limit repeated manual requests for the same payer and period to one per hour.
 var recent bool;e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM sms_messages WHERE user_id=$1 AND fee_id=$2 AND period_year=$3 AND period_month=$4 AND kind='reminder' AND NOT automatic AND created_at>now()-interval '1 hour')`,in.PayerID,in.FeeID,in.Year,in.Month).Scan(&recent);if e!=nil{return result,e};if recent{return result,&ledger.Error{Status:429,Code:"reminder_rate_limit",Message:"A reminder was already requested within the last hour"}}
 recipient,e:=cryptox.Open(s.Auth.Config.DataKey,phone,"users:"+in.PayerID+":phone");if e!=nil{return result,e}
 result.SMSID,e=sms.Queue(ctx,tx,s.Auth.Config,sms.Message{InstitutionID:u.InstitutionID,UserID:in.PayerID,Kind:"reminder",Recipient:recipient,Body:reminderText(name,balance,in.Year,in.Month),FeeID:in.FeeID,Year:in.Year,Month:in.Month});if e!=nil{return result,e}
 result.ScheduledAt=sms.ReminderTime(time.Now());if e=push.Queue(ctx,tx,s.Auth.Config,push.Message{UserID:in.PayerID,Kind:"reminder",Title:"Fee reminder",Body:pushReminderText(name,in.Year,in.Month),Route:"/pay",RunAt:result.ScheduledAt});e!=nil{return result,e};if e=ledger.Audit(ctx,tx,u,"sms.reminder_queued",result.SMSID);e!=nil{return result,e};return result,tx.Commit(ctx)
}
func reminderText(name string,amount int64,year,month int)string{
 name=strings.Join(strings.Fields(name)," ");r:=[]rune(name);if len(r)>45{name=string(r[:45])}
 return fmt.Sprintf("Ledgify: %s %04d-%02d balance: %s. Please settle with the school. Thank you.",name,year,month,sms.Money(amount))
}
func(s Service) runReminders(ctx context.Context){
 ticker:=time.NewTicker(time.Minute);defer ticker.Stop()
 for{now:=time.Now();if !sms.ReminderTime(now).After(now){work,cancel:=context.WithTimeout(ctx,45*time.Second);for i:=0;i<10&&work.Err()==nil;i++{n,e:=s.autoReminders(work,now);if e!=nil||n<100{break}};cancel();work,cancel=context.WithTimeout(ctx,45*time.Second);for i:=0;i<10&&work.Err()==nil;i++{n,e:=s.autoPushReminders(work,now);if e!=nil||n<100{break}};cancel()};select{case <-ctx.Done():return;case <-ticker.C:}}
}
func(s Service) autoReminders(ctx context.Context,now time.Time)(int,error){
 local:=now.In(time.FixedZone("Asia/Manila",8*3600));year,month,day:=local.Year(),int(local.Month()),local.Day();date:=time.Date(year,local.Month(),day,0,0,0,0,time.UTC)
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return 0,e};defer tx.Rollback(context.Background())
 // One scheduler at a time across replicas. The partial unique index is a
 // second guard against duplicate daily reminders.
 var locked bool;if e=tx.QueryRow(ctx,`SELECT pg_try_advisory_xact_lock(hashtextextended('ledgify:daily-reminders',0))`).Scan(&locked);e!=nil||!locked{return 0,e}
 rows,e:=tx.Query(ctx,`SELECT u.institution_id::text,u.id::text,u.phone,f.id::text,f.name,(f.amount_centavos-COALESCE(p.total,0))::bigint FROM users u JOIN fees f ON f.institution_id=u.institution_id LEFT JOIN LATERAL (SELECT sum(amount_centavos) AS total FROM payments WHERE payer_id=u.id AND fee_id=f.id AND period_year=$1 AND period_month=$2 AND status='posted') p ON true WHERE u.role='payer' AND u.status='active' AND u.deleted_at IS NULL AND u.sms_opt_in AND u.phone IS NOT NULL AND f.status='active' AND f.deleted_at IS NULL AND (f.program='All Levels' OR f.program=u.program) AND f.due_day<=$3 AND f.amount_centavos>COALESCE(p.total,0) AND NOT EXISTS(SELECT 1 FROM sms_messages m WHERE m.user_id=u.id AND m.fee_id=f.id AND m.period_year=$1 AND m.period_month=$2 AND m.reminder_date=$4::date AND m.kind='reminder' AND m.automatic) ORDER BY u.id,f.id LIMIT 100`,year,month,day,date)
 if e!=nil{return 0,e};type entry struct{m sms.Message;phone []byte;name string;amount int64};batch:=[]entry{}
 for rows.Next(){var x entry;if e=rows.Scan(&x.m.InstitutionID,&x.m.UserID,&x.phone,&x.m.FeeID,&x.name,&x.amount);e!=nil{rows.Close();return 0,e};batch=append(batch,x)};e=rows.Err();rows.Close();if e!=nil{return 0,e}
 for _,x:=range batch{x.m.Recipient,e=cryptox.Open(s.Auth.Config.DataKey,x.phone,"users:"+x.m.UserID+":phone");if e!=nil{return 0,e};x.m.Kind="reminder";x.m.Body=reminderText(x.name,x.amount,year,month);x.m.Year=year;x.m.Month=month;x.m.Automatic=true;x.m.ReminderDate=&date;end:=time.Date(year,local.Month(),day,19,0,0,0,local.Location());x.m.ExpiresAt=&end;if _,e=sms.Queue(ctx,tx,s.Auth.Config,x.m);e!=nil{return 0,e}}
 return len(batch),tx.Commit(ctx)
}

func pushReminderText(name string,year,month int)string{return fmt.Sprintf("%s for %04d-%02d is due.",strings.Join(strings.Fields(name)," "),year,month)}
func(s Service) autoPushReminders(ctx context.Context,now time.Time)(int,error){
 local:=now.In(time.FixedZone("Asia/Manila",8*3600));if local.Hour()<8||local.Hour()>=19{return 0,nil};year,month,day:=local.Year(),int(local.Month()),local.Day();date:=time.Date(year,local.Month(),day,0,0,0,0,time.UTC);end:=time.Date(year,local.Month(),day,19,0,0,0,local.Location());if !time.Now().Before(end){return 0,nil}
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return 0,e};defer tx.Rollback(context.Background())
 var locked bool;if e=tx.QueryRow(ctx,`SELECT pg_try_advisory_xact_lock(hashtextextended('ledgify:daily-push-reminders',0))`).Scan(&locked);e!=nil||!locked{return 0,e}
 rows,e:=tx.Query(ctx,`SELECT u.id::text,f.id::text,f.name FROM users u JOIN fees f ON f.institution_id=u.institution_id LEFT JOIN LATERAL (SELECT sum(amount_centavos) AS total FROM payments WHERE payer_id=u.id AND fee_id=f.id AND period_year=$1 AND period_month=$2 AND status='posted') p ON true WHERE u.role='payer' AND u.status='active' AND u.deleted_at IS NULL AND NOT u.must_change_password AND f.status='active' AND f.deleted_at IS NULL AND (f.program='All Levels' OR f.program=u.program) AND f.due_day<=$3 AND f.amount_centavos>COALESCE(p.total,0) AND EXISTS(SELECT 1 FROM push_tokens t JOIN sessions se ON se.user_id=t.user_id AND se.family_id=t.session_family_id WHERE t.user_id=u.id AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now()) AND NOT EXISTS(SELECT 1 FROM push_reminders m WHERE m.user_id=u.id AND m.fee_id=f.id AND m.period_year=$1 AND m.period_month=$2 AND m.reminder_date=$4::date) ORDER BY u.id,f.id LIMIT 100`,year,month,day,date)
 if e!=nil{return 0,e};type entry struct{user,fee,name string};batch:=[]entry{}
 for rows.Next(){var x entry;if e=rows.Scan(&x.user,&x.fee,&x.name);e!=nil{rows.Close();return 0,e};batch=append(batch,x)};e=rows.Err();rows.Close();if e!=nil{return 0,e}
 for _,x:=range batch{
  tag,e:=tx.Exec(ctx,`INSERT INTO push_reminders(user_id,fee_id,period_year,period_month,reminder_date) VALUES($1,$2,$3,$4,$5::date) ON CONFLICT DO NOTHING`,x.user,x.fee,year,month,date);if e!=nil{return 0,e};if tag.RowsAffected()==0{continue}
  if e=push.Queue(ctx,tx,s.Auth.Config,push.Message{UserID:x.user,Kind:"reminder",Title:"Fee reminder",Body:pushReminderText(x.name,year,month),Route:"/pay",ExpiresAt:&end});e!=nil{return 0,e}
 }
 return len(batch),tx.Commit(ctx)
}
