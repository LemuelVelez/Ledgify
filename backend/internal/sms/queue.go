package sms

import (
 "context"
 "fmt"
 "time"

 "ledgify/backend/internal/config"
 "ledgify/backend/internal/cryptox"
 "github.com/jackc/pgx/v5"
)

type Message struct {
 InstitutionID, UserID, Kind, Recipient, Body string
 FeeID, ChallengeID string
 Year, Month int
 Automatic, ContactSnapshot bool
 ReminderDate *time.Time
 ExpiresAt *time.Time
}

func Money(n int64) string {if n<0{return "-"+Money(-n)};return fmt.Sprintf("PHP %d.%02d",n/100,n%100)}
var manila=time.FixedZone("Asia/Manila",8*3600)
func ReminderTime(now time.Time)time.Time{
 local:=now.In(manila);if local.Hour()>=8&&local.Hour()<19{return now}
 day:=local.Day();if local.Hour()>=19{day++};return time.Date(local.Year(),local.Month(),day,8,0,0,0,manila)
}

// Queue and its durable job are committed atomically by the caller. No provider
// request is performed inside a payment transaction.
func Queue(ctx context.Context,tx pgx.Tx,c config.Config,m Message)(string,error){
 recipient,e:=cryptox.NormalizePhone(m.Recipient);if e!=nil{return "",e};if recipient==""{return "",nil}
 var id string;if e=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&id);e!=nil{return "",e}
 phone,e:=cryptox.Seal(c.DataKey,recipient,"sms:"+id+":recipient");if e!=nil{return "",e}
 text,e:=cryptox.Seal(c.DataKey,m.Body,"sms:"+id+":body");if e!=nil{return "",e}
 tag,e:=tx.Exec(ctx,`INSERT INTO sms_messages(id,institution_id,user_id,kind,recipient_encrypted,body_encrypted,fee_id,period_year,period_month,reminder_date,otp_challenge_id,automatic,expires_at,contact_snapshot) VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,NULLIF($7,'')::uuid,NULLIF($8,0),NULLIF($9,0),$10,NULLIF($11,'')::uuid,$12,$13,$14) ON CONFLICT DO NOTHING`,id,m.InstitutionID,m.UserID,m.Kind,phone,text,m.FeeID,m.Year,m.Month,m.ReminderDate,m.ChallengeID,m.Automatic,m.ExpiresAt,m.ContactSnapshot)
 if e!=nil||tag.RowsAffected()==0{return "",e}
 priority:=0;runAt:=time.Now();if m.Kind=="otp"{priority=100};if m.Kind=="security"{priority=50};if m.Kind=="reminder"{runAt=ReminderTime(runAt)}
 _,e=tx.Exec(ctx,`INSERT INTO jobs(kind,payload,priority,run_at) VALUES('sms_send',jsonb_build_object('smsId',$1::text),$2,$3)`,id,priority,runAt);return id,e
}
