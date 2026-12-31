package jobs

import (
 "context"
 "encoding/json"
 "encoding/hex"
 "errors"
 "strings"
 "time"

 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/mail"
 "ledgify/backend/internal/push"
 "ledgify/backend/internal/sms"
 "github.com/jackc/pgx/v5"
)

type smsRecord struct{ID,Kind,Status,User,Institution,Challenge string;Recipient,Body []byte;Expires *time.Time;Snapshot bool}
func(s Service) validChallenge(ctx context.Context,id,channel string)(bool,error){
 if id==""{return true,nil};var valid bool
 e:=s.Auth.DB.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM otp_challenges o JOIN users u ON u.id=o.user_id JOIN sessions se ON se.id=o.session_id AND se.user_id=u.id WHERE o.id=$1 AND o.channel=$2 AND o.status='pending' AND o.expires_at>now() AND u.status='active' AND u.deleted_at IS NULL AND NOT u.must_change_password AND (u.payout_blocked_until IS NULL OR u.payout_blocked_until<=now()) AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now())`,id,channel).Scan(&valid);return valid,e
}
func(s Service) deliverSMS(ctx context.Context,j job)error{
 var p struct{SMSID string `json:"smsId"`};if json.Unmarshal(j.Payload,&p)!=nil||p.SMSID==""{return s.complete(ctx,j,failed())}
 var m smsRecord
 e:=s.Auth.DB.QueryRow(ctx,`SELECT id::text,kind,status,COALESCE(user_id::text,''),institution_id::text,COALESCE(otp_challenge_id::text,''),recipient_encrypted,body_encrypted,expires_at,contact_snapshot FROM sms_messages WHERE id=$1`,p.SMSID).Scan(&m.ID,&m.Kind,&m.Status,&m.User,&m.Institution,&m.Challenge,&m.Recipient,&m.Body,&m.Expires,&m.Snapshot)
 if errors.Is(e,pgx.ErrNoRows){return s.complete(ctx,j,failed())};if e!=nil{return e};if m.Status!="queued"{return s.complete(ctx,j,done())}
 now:=time.Now();if m.Expires!=nil&&!now.Before(*m.Expires){return s.saveSMS(ctx,j,m.ID,"failed","expired",nil,failed())}
 if m.Kind=="otp" {if m.Challenge==""||m.Expires==nil{return s.saveSMS(ctx,j,m.ID,"failed","invalid_challenge",nil,failed())};ok,e:=s.validChallenge(ctx,m.Challenge,"sms");if e!=nil{return e};if !ok{return s.saveSMS(ctx,j,m.ID,"failed","invalid_challenge",nil,failed())}}
 if m.Kind=="reminder"{if next:=sms.ReminderTime(now);next.After(now){return s.complete(ctx,j,later(next))}}
 recipient,e:=cryptox.Open(s.Auth.Config.DataKey,m.Recipient,"sms:"+m.ID+":recipient");if e!=nil{return e}
 body,e:=cryptox.Open(s.Auth.Config.DataKey,m.Body,"sms:"+m.ID+":body");if e!=nil{return e}
 // Recheck current consent and destination before ordinary queued messages.
 // Old-contact security notifications intentionally use the previous address.
 if !m.Snapshot{
  var phone []byte;var opted,active bool
  e=s.Auth.DB.QueryRow(ctx,`SELECT phone,sms_opt_in,status='active' AND deleted_at IS NULL FROM users WHERE id=$1 AND institution_id=$2`,m.User,m.Institution).Scan(&phone,&opted,&active)
  if errors.Is(e,pgx.ErrNoRows){return s.saveSMS(ctx,j,m.ID,"failed","recipient_unavailable",nil,failed())};if e!=nil{return e}
  if !active||len(phone)==0||(!opted&&m.Kind!="otp"&&m.Kind!="security"){return s.saveSMS(ctx,j,m.ID,"failed","recipient_unavailable",nil,failed())}
  current,e:=cryptox.Open(s.Auth.Config.DataKey,phone,"users:"+m.User+":phone");if e!=nil{return e};if current!=recipient{return s.saveSMS(ctx,j,m.ID,"failed","recipient_changed",nil,failed())}
 }
 if m.Kind=="reminder"{
  var stillDue bool
  e=s.Auth.DB.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM sms_messages m JOIN fees f ON f.id=m.fee_id AND f.institution_id=m.institution_id JOIN users u ON u.id=m.user_id AND u.institution_id=m.institution_id WHERE m.id=$1 AND u.role='payer' AND f.status='active' AND f.deleted_at IS NULL AND (f.program='All Levels' OR f.program=u.program) AND f.amount_centavos>COALESCE((SELECT sum(p.amount_centavos) FROM payments p WHERE p.payer_id=u.id AND p.fee_id=f.id AND p.period_year=m.period_year AND p.period_month=m.period_month AND p.status='posted'),0))`,m.ID).Scan(&stillDue);if e!=nil{return e};if !stillDue{return s.saveSMS(ctx,j,m.ID,"failed","no_balance_due",nil,failed())}
 }
 sendCtx:=ctx;cancelSend:=func(){};if m.Expires!=nil{sendCtx,cancelSend=context.WithDeadline(ctx,*m.Expires)};defer cancelSend()
 result,e:=sms.Send(sendCtx,s.Auth.Config,m.ID,recipient,body)
 if e==nil{return s.saveSMS(ctx,j,m.ID,"accepted","",&result,done())}
 var delivery *sms.DeliveryError;if !errors.As(e,&delivery){return e}
 next:=time.Now().Add(backoff(j.Attempts));if delivery.Retry&&j.Attempts<12&&(m.Expires==nil||next.Before(*m.Expires)){return s.complete(ctx,j,later(next))}
 return s.saveSMS(ctx,j,m.ID,"failed",delivery.Code,nil,failed())
}
func(s Service) saveSMS(ctx context.Context,j job,id,status,code string,result *sms.Result,o outcome)error{
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background());if e=s.lockJob(ctx,tx,j);e!=nil{return e}
 batch:="";var warning []byte
 if result!=nil{batch=result.BatchID;if len(result.Warning)>0&&string(result.Warning)!="null"{warning,e=cryptox.Seal(s.Auth.Config.DataKey,string(result.Warning),"sms:"+id+":warning");if e!=nil{return e}}}
 _,e=tx.Exec(ctx,`UPDATE sms_messages SET status=CASE WHEN status='queued' THEN $2 ELSE status END,batch_id=COALESCE(NULLIF($3,''),batch_id),warning_encrypted=COALESCE($4,warning_encrypted),error_code=CASE WHEN status='queued' THEN NULLIF($5,'') ELSE error_code END,body_encrypted=NULL,updated_at=now() WHERE id=$1`,id,status,batch,warning,code);if e!=nil{return e}
 if e=finish(ctx,tx,j,o);e!=nil{return e};return tx.Commit(ctx)
}
func(s Service) deliverEmail(ctx context.Context,j job)error{
 var p struct{Email,Body,Subject []byte;ChallengeID string `json:"challengeId"`;ExpiresAt *time.Time `json:"expiresAt"`}
 if json.Unmarshal(j.Payload,&p)!=nil{return s.complete(ctx,j,failed())}
 if p.ExpiresAt!=nil&&!time.Now().Before(*p.ExpiresAt){return s.complete(ctx,j,failed())}
 if p.ChallengeID!=""{ok,e:=s.validChallenge(ctx,p.ChallengeID,"email");if e!=nil{return e};if !ok||p.ExpiresAt==nil{return s.complete(ctx,j,failed())}}
 email,e:=cryptox.Open(s.Auth.Config.DataKey,p.Email,"jobs:"+j.ID+":email");if e!=nil{return e}
 body,e:=cryptox.Open(s.Auth.Config.DataKey,p.Body,"jobs:"+j.ID+":body");if e!=nil{return e}
 subject,e:=cryptox.Open(s.Auth.Config.DataKey,p.Subject,"jobs:"+j.ID+":subject");if e!=nil{return e}
 // Postgres encode(base64) may contain newlines; Go's JSON byte decoder supports them.
 if strings.TrimSpace(email)==""{return s.complete(ctx,j,failed())}
 sendCtx:=ctx;cancelSend:=func(){};if p.ExpiresAt!=nil{sendCtx,cancelSend=context.WithDeadline(ctx,*p.ExpiresAt)};defer cancelSend()
 if e=mail.Send(sendCtx,s.Auth.Config,email,subject,body);e==nil{return s.complete(ctx,j,done())}
 next:=time.Now().Add(backoff(j.Attempts));if j.Attempts>=8||(p.ExpiresAt!=nil&&!next.Before(*p.ExpiresAt)){return s.complete(ctx,j,failed())};return s.complete(ctx,j,later(next))
}

func(s Service) deliverPush(ctx context.Context,j job)error{
 var p struct{TokenID string `json:"tokenId"`;UserID string `json:"userId"`;Kind string `json:"kind"`;Route string `json:"route"`;EntityID string `json:"entityId"`;Title,Body []byte;ExpiresAt *time.Time `json:"expiresAt"`}
 if json.Unmarshal(j.Payload,&p)!=nil||p.TokenID==""||p.UserID==""||j.Attempts>8||(p.ExpiresAt!=nil&&!time.Now().Before(*p.ExpiresAt)){return s.complete(ctx,j,failed())}
 var encrypted,lookup []byte;var family string;var updated time.Time
 e:=s.Auth.DB.QueryRow(ctx,`SELECT p.token_encrypted,p.token_lookup,p.session_family_id::text,p.updated_at FROM push_tokens p JOIN users u ON u.id=p.user_id WHERE p.id=$1 AND p.user_id=$2 AND u.status='active' AND u.deleted_at IS NULL AND NOT u.must_change_password AND EXISTS(SELECT 1 FROM sessions se WHERE se.user_id=p.user_id AND se.family_id=p.session_family_id AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now())`,p.TokenID,p.UserID).Scan(&encrypted,&lookup,&family,&updated)
 if errors.Is(e,pgx.ErrNoRows){return s.complete(ctx,j,failed())};if e!=nil{return e}
 token,e:=cryptox.Open(s.Auth.Config.DataKey,encrypted,"push_tokens:"+hex.EncodeToString(lookup)+":token");if e!=nil{return s.complete(ctx,j,failed())}
 title,e:=cryptox.Open(s.Auth.Config.DataKey,p.Title,"jobs:"+j.ID+":title");if e!=nil{return s.complete(ctx,j,failed())}
 body,e:=cryptox.Open(s.Auth.Config.DataKey,p.Body,"jobs:"+j.ID+":body");if e!=nil{return s.complete(ctx,j,failed())}
 ttl:=time.Hour;sendCtx:=ctx;cancelSend:=func(){};if p.ExpiresAt!=nil{ttl=time.Until(*p.ExpiresAt);if ttl<=0{return s.complete(ctx,j,failed())};sendCtx,cancelSend=context.WithDeadline(ctx,*p.ExpiresAt)};defer cancelSend()
 e=push.Send(sendCtx,s.Auth.Config,token,title,body,map[string]string{"kind":p.Kind,"route":p.Route,"entityId":p.EntityID,"userId":p.UserID},ttl)
 if e==nil{return s.complete(ctx,j,done())}
 var delivery *push.DeliveryError;if !errors.As(e,&delivery){return e}
 if delivery.InvalidToken{
  tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background());if e=s.lockJob(ctx,tx,j);e!=nil{return e}
  // Do not remove a token registered again or moved to a different session during delivery.
  if _,e=tx.Exec(ctx,`DELETE FROM push_tokens WHERE id=$1 AND user_id=$2 AND session_family_id=$3 AND updated_at=$4`,p.TokenID,p.UserID,family,updated);e!=nil{return e};if e=finish(ctx,tx,j,failed());e!=nil{return e};return tx.Commit(ctx)
 }
 delay:=backoff(j.Attempts);if delivery.RetryAfter>delay{delay=delivery.RetryAfter};next:=time.Now().Add(delay)
 if delivery.Retry&&j.Attempts<8&&(p.ExpiresAt==nil||next.Before(*p.ExpiresAt)){return s.complete(ctx,j,later(next))};return s.complete(ctx,j,failed())
}
