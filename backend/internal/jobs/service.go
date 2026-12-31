package jobs

import (
 "context"
 "encoding/json"
 "errors"
 "log/slog"
 "time"

 "ledgify/backend/internal/auth"
 "github.com/jackc/pgx/v5"
)

type Service struct{Auth auth.Service}
type job struct{ID,Kind,Lease string;Payload json.RawMessage;Attempts int}
type outcome struct{Status string;At time.Time}
func done()outcome{return outcome{Status:"succeeded"}}
func failed()outcome{return outcome{Status:"failed"}}
func later(t time.Time)outcome{return outcome{Status:"pending",At:t}}
func backoff(attempt int)time.Duration{if attempt<1{attempt=1};if attempt>8{attempt=8};return time.Duration(1<<attempt)*5*time.Second}

// Claim jobs atomically with a renewable recovery lease. A stale worker cannot
// mark a job complete after another worker has acquired it.
func(s Service) claim(ctx context.Context)(job,error){
 var j job
 e:=s.Auth.DB.QueryRow(ctx,`WITH next AS (SELECT id FROM jobs WHERE kind IN ('sms_send','email_send','push_send','payment_receipt','payment_voided','contact_changed') AND status IN ('pending','running') AND run_at<=now() ORDER BY priority DESC,run_at,id FOR UPDATE SKIP LOCKED LIMIT 1) UPDATE jobs j SET status='running',lease_token=gen_random_uuid(),attempts=attempts+1,locked_at=now(),run_at=now()+interval '2 minutes',updated_at=now() FROM next WHERE j.id=next.id RETURNING j.id::text,j.kind,j.lease_token::text,j.payload,j.attempts`).Scan(&j.ID,&j.Kind,&j.Lease,&j.Payload,&j.Attempts);return j,e
}
func finish(ctx context.Context,tx pgx.Tx,j job,o outcome)error{
 if o.At.IsZero(){o.At=time.Now()}
 _,e:=tx.Exec(ctx,`UPDATE jobs SET status=$3,run_at=$4,lease_token=NULL,locked_at=NULL,updated_at=now(),payload=CASE WHEN $3 IN ('succeeded','failed') THEN '{}'::jsonb ELSE payload END WHERE id=$1 AND lease_token=$2 AND status='running'`,j.ID,j.Lease,o.Status,o.At);return e
}
func(s Service) complete(ctx context.Context,j job,o outcome)error{
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background());if e=finish(ctx,tx,j,o);e!=nil{return e};return tx.Commit(ctx)
}
func(s Service) lockJob(ctx context.Context,tx pgx.Tx,j job)error{var id string;return tx.QueryRow(ctx,`SELECT id::text FROM jobs WHERE id=$1 AND lease_token=$2 AND status='running' FOR UPDATE`,j.ID,j.Lease).Scan(&id)}
func(s Service) runOne(ctx context.Context)(bool,error){
 j,e:=s.claim(ctx);if errors.Is(e,pgx.ErrNoRows){return false,nil};if e!=nil{return false,e}
 work,cancel:=context.WithTimeout(ctx,45*time.Second);defer cancel()
 switch j.Kind{case "sms_send":e=s.deliverSMS(work,j);case "email_send":e=s.deliverEmail(work,j);case "push_send":e=s.deliverPush(work,j);case "payment_receipt","payment_voided","contact_changed":e=s.expand(work,j)}
 if e!=nil&&ctx.Err()==nil{
  // Unexpected storage errors are retried without logging payload or provider details.
  slog.Warn("notification job deferred","kind",j.Kind)
  save,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel()
  next:=time.Now().Add(backoff(j.Attempts));o:=later(next)
  if j.Kind=="push_send"{var p struct{ExpiresAt *time.Time `json:"expiresAt"`};if j.Attempts>=8||json.Unmarshal(j.Payload,&p)!=nil||(p.ExpiresAt!=nil&&!next.Before(*p.ExpiresAt)){o=failed()}}
  e=s.complete(save,j,o)
 }
 return true,e
}
func(s Service) Run(ctx context.Context){
 // A separate scheduler prevents a busy delivery queue from starving reminders.
 go s.runReminders(ctx)
 tick:=time.NewTicker(2*time.Second);defer tick.Stop()
 for {for n:=0;n<20&&ctx.Err()==nil;n++{worked,e:=s.runOne(ctx);if e!=nil||!worked{break}};select{case <-ctx.Done():return;case <-tick.C:}}
}
