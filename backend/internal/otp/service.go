package otp

import (
 "context"
 "crypto/hmac"
 "crypto/rand"
 "crypto/sha256"
 "encoding/json"
 "errors"
 "fmt"
 "math/big"
 "strings"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/mail"
 "ledgify/backend/internal/rbac"
 "ledgify/backend/internal/push"
 "ledgify/backend/internal/sms"
 "github.com/jackc/pgx/v5"
)

type Service struct{Auth auth.Service}
// Binding is constructed by the financial service from validated database
// records, not copied from the confirmation request. Payload contains any
// proposed account details. It is encrypted in the challenge row.
type Binding struct{
 Action string `json:"action"`
 Beneficiary string `json:"beneficiary"`
 Amount int64 `json:"amountCentavos"`
 Fee int64 `json:"transferFeeCentavos"`
 AccountID string `json:"accountId"`
 AccountVersion int64 `json:"accountVersion"`
 Destination string `json:"maskedDestination"`
 Payload json.RawMessage `json:"payload,omitempty"`
}
type Challenge struct{
 ID string `json:"challengeId"`
 Channel string `json:"channel"`
 Destination string `json:"maskedDestination"`
 ExpiresAt time.Time `json:"expiresAt"`
 ResendAt time.Time `json:"resendAt"`
 Channels []string `json:"availableChannels"`
}
type actor struct{ID,Institution,Email,Phone,Password string;Role rbac.Role;PhoneChanged,EmailChanged,Blocked *time.Time;PasswordFailures,CodeFailures int}
type stored struct{ID,User,Session,Action,Beneficiary,Channel,Status string;Hash,Code,Payload []byte;Attempts int;Expires,Sent time.Time}

func permission(b Binding)string{
 switch b.Action{case "payout":if b.Beneficiary=="platform"{return "payouts.platform.write"};if b.Beneficiary=="school"{return "payouts.school.write"}
 case "account_set":if b.Beneficiary=="platform"{return "payout_accounts.platform.write"}
 case "account_submit":if b.Beneficiary=="school"{return "payout_accounts.school.submit"}
 case "account_approve":if b.Beneficiary=="school"{return "payout_accounts.school.approve"}}
 return ""
}
func validate(b Binding)error{
 if permission(b)==""||b.Fee<0||b.Amount<0||b.Fee>b.Amount||len(b.Destination)>200||len(b.Payload)>16000||(b.AccountID!=""&&!ledger.ValidID(b.AccountID))||b.AccountVersion<0{return ledger.Bad("Invalid confirmation details")}
 if b.Action=="payout"&&(!ledger.ValidAmount(b.Amount)||b.Amount<=b.Fee||b.AccountID==""||b.AccountVersion<1){return ledger.Bad("Invalid payout confirmation")}
 if b.Action=="account_approve"&&(b.AccountID==""||b.AccountVersion<1){return ledger.Bad("Invalid account confirmation")}
 return nil
}
// All OTP mutations lock the institution then the user. Financial transactions
// must use this same ordering when consuming a challenge and moving money.
func(s Service) LockActor(ctx context.Context,tx pgx.Tx,u auth.User,session string)(actor,error){
 var a actor;var encrypted []byte;var active bool
 if !ledger.ValidID(session)||!ledger.ValidID(u.ID)||!ledger.ValidID(u.InstitutionID)||u.MustChangePassword{return a,ledger.Forbidden()}
 if _,e:=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR NO KEY UPDATE`,u.InstitutionID);e!=nil{return a,e}
 e:=tx.QueryRow(ctx,`SELECT id::text,institution_id::text,email,phone,password_hash,role,phone_changed_at,email_changed_at,payout_blocked_until,payout_password_failures,payout_code_failures,status='active' AND deleted_at IS NULL AND NOT must_change_password AND EXISTS(SELECT 1 FROM sessions se WHERE se.id=$3 AND se.user_id=users.id AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now()) FROM users WHERE id=$1 AND institution_id=$2 FOR UPDATE`,u.ID,u.InstitutionID,session).Scan(&a.ID,&a.Institution,&a.Email,&encrypted,&a.Password,&a.Role,&a.PhoneChanged,&a.EmailChanged,&a.Blocked,&a.PasswordFailures,&a.CodeFailures,&active)
 if errors.Is(e,pgx.ErrNoRows){return a,ledger.Forbidden()};if e!=nil{return a,e};if !active||a.Role!=u.Role||!rbac.Allows(a.Role,"payouts.write"){return a,ledger.Forbidden()}
 if a.Blocked!=nil&&time.Now().Before(*a.Blocked){return a,&ledger.Error{Status:429,Code:"payout_blocked",Message:"Financial confirmations are temporarily blocked. Try again after 30 minutes."}}
 if a.Blocked!=nil{_,e=tx.Exec(ctx,`UPDATE users SET payout_blocked_until=NULL,payout_password_failures=0,payout_code_failures=0 WHERE id=$1`,a.ID);if e!=nil{return a,e};a.PasswordFailures=0;a.CodeFailures=0}
 if len(encrypted)>0{a.Phone,e=cryptox.Open(s.Auth.Config.DataKey,encrypted,"users:"+a.ID+":phone");if e!=nil{return a,e}}
 return a,nil
}
func(a actor) channels(now time.Time)[]string{
 out:=[]string{};if a.Phone!=""&&(a.PhoneChanged==nil||!now.Before(a.PhoneChanged.Add(24*time.Hour))){out=append(out,"sms")};if a.Email!=""&&(a.EmailChanged==nil||!now.Before(a.EmailChanged.Add(24*time.Hour))){out=append(out,"email")};return out
}
type DeliveryChannel struct{Channel string `json:"channel"`;MaskedDestination string `json:"maskedDestination"`}
func(s Service) available(a actor,now time.Time)[]string{
 out:=[]string{};for _,c:=range a.channels(now){if c=="sms"&&s.Auth.Config.MySMSBaseURL!=""&&s.Auth.Config.MySMSAPIKey!=""{out=append(out,c)};if c=="email"&&s.Auth.Config.GmailUser!=""&&s.Auth.Config.GmailAppPassword!=""{out=append(out,c)}};return out
}
func(s Service) Channels(ctx context.Context,u auth.User,session string)([]DeliveryChannel,error){
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return nil,e};defer tx.Rollback(context.Background())
 a,e:=s.LockActor(ctx,tx,u,session);if e!=nil{return nil,e};out:=[]DeliveryChannel{}
 for _,c:=range s.available(a,time.Now()){destination:=maskEmail(a.Email);if c=="sms"{destination=sms.MaskPhone(a.Phone)};out=append(out,DeliveryChannel{Channel:c,MaskedDestination:destination})}
 if e=tx.Commit(ctx);e!=nil{return nil,e};return out,nil
}
func maskEmail(v string)string{local,domain,ok:=strings.Cut(v,"@");if !ok||local==""{return "••••"};return string([]rune(local)[0])+"•••@"+domain}
func has(xs []string,v string)bool{for _,x:=range xs{if x==v{return true}};return false}
func(s Service) digest(user,session,id string,b Binding)([]byte,[]byte,error){
 raw,e:=json.Marshal(b);if e!=nil{return nil,nil,e}
 mac:=hmac.New(sha256.New,s.Auth.Config.OTPKey);mac.Write([]byte("binding\x00"+user+"\x00"+session+"\x00"+id+"\x00"));mac.Write(raw);return raw,mac.Sum(nil),nil
}
func(s Service) codeDigest(id,code string,binding []byte)[]byte{mac:=hmac.New(sha256.New,s.Auth.Config.OTPKey);mac.Write([]byte("code\x00"+id+"\x00"+code+"\x00"));mac.Write(binding);return mac.Sum(nil)}
func(s Service) issue(ctx context.Context,tx pgx.Tx,a actor,session string,b Binding,channel string)(Challenge,error){
 var out Challenge;now:=time.Now().UTC();out.Channels=s.available(a,now)
 if !has(out.Channels,channel){return out,ledger.Bad("Selected contact channel is unavailable or was changed within the last 24 hours")}
 var count int;if e:=tx.QueryRow(ctx,`SELECT count(*) FROM otp_challenges WHERE user_id=$1 AND created_at>now()-interval '1 hour'`,a.ID).Scan(&count);e!=nil{return out,e};if count>=5{return out,&ledger.Error{Status:429,Code:"otp_rate_limit",Message:"A maximum of five codes may be requested per hour"}}
 if e:=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&out.ID);e!=nil{return out,e}
 raw,binding,e:=s.digest(a.ID,session,out.ID,b);if e!=nil{return out,e};encrypted,e:=cryptox.Seal(s.Auth.Config.DataKey,string(raw),"otp:"+out.ID+":binding");if e!=nil{return out,e}
 n,e:=rand.Int(rand.Reader,big.NewInt(1000000));if e!=nil{return out,e};code:=fmt.Sprintf("%06d",n.Int64())
 out.Channel=channel;out.ExpiresAt=now.Add(s.Auth.Config.OTPTTL);out.ResendAt=now.Add(time.Minute)
 _,e=tx.Exec(ctx,`INSERT INTO otp_challenges(id,user_id,session_id,action,beneficiary,amount_centavos,transfer_fee_centavos,account_id,action_payload,binding_hash,code_hmac,channel,expires_at,last_sent_at) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,'')::uuid,$9,$10,$11,$12,$13,$14)`,out.ID,a.ID,session,b.Action,b.Beneficiary,b.Amount,b.Fee,b.AccountID,encrypted,binding,s.codeDigest(out.ID,code,binding),channel,out.ExpiresAt,now);if e!=nil{return out,e}
 action:="change your payout account";switch b.Action{case "payout":action="withdraw "+sms.Money(b.Amount);case "account_submit":action="submit a school payout account";case "account_approve":action="approve a school payout account"}
 if b.Destination!=""{action+=" to "+b.Destination}
 text:=fmt.Sprintf("Ledgify: %s is your code to %s. Valid for %d minutes. Never share this code.",code,action,int(s.Auth.Config.OTPTTL/time.Minute))
 if channel=="sms"{out.Destination=sms.MaskPhone(a.Phone);_,e=sms.Queue(ctx,tx,s.Auth.Config,sms.Message{InstitutionID:a.Institution,UserID:a.ID,Kind:"otp",Recipient:a.Phone,Body:text,ChallengeID:out.ID,ExpiresAt:&out.ExpiresAt})}else{out.Destination=maskEmail(a.Email);e=mail.Queue(ctx,tx,s.Auth.Config,a.Email,"Ledgify confirmation code",text,out.ID,&out.ExpiresAt,100)}
 if e!=nil{return Challenge{},e};return out,nil
}
func(s Service) block(ctx context.Context,tx pgx.Tx,a actor)error{
 if _,e:=tx.Exec(ctx,`UPDATE users SET payout_blocked_until=now()+interval '30 minutes' WHERE id=$1`,a.ID);e!=nil{return e}
 if _,e:=tx.Exec(ctx,`UPDATE otp_challenges SET status='cancelled',action_payload=NULL WHERE user_id=$1 AND status='pending'`,a.ID);e!=nil{return e}
 text:="Ledgify: Financial confirmations are blocked for 30 minutes due to failed verification attempts. Contact the school if this was not you."
 if a.Phone!=""{if _,e:=sms.Queue(ctx,tx,s.Auth.Config,sms.Message{InstitutionID:a.Institution,UserID:a.ID,Kind:"security",Recipient:a.Phone,Body:text});e!=nil{return e}}
 if e:=mail.Queue(ctx,tx,s.Auth.Config,a.Email,"Ledgify security alert",text,"",nil,50);e!=nil{return e}
 return push.Queue(ctx,tx,s.Auth.Config,push.Message{UserID:a.ID,Kind:"security",Title:"Security alert",Body:"Financial confirmations are blocked for 30 minutes.",Route:"/more",Priority:50})
}
// Prepare verifies the password before queuing a challenge. Failed-password
// counters must commit even when the request returns an authorization error.
func(s Service) Prepare(ctx context.Context,u auth.User,session,password,channel string,b Binding)(Challenge,error){
 var out Challenge;if e:=validate(b);e!=nil{return out,e}
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return out,e};defer tx.Rollback(context.Background())
 a,e:=s.LockActor(ctx,tx,u,session);if e!=nil{return out,e};if !rbac.Allows(a.Role,permission(b)){return out,ledger.Forbidden()}
 if !auth.VerifyPassword(password,a.Password){
  if _,e=tx.Exec(ctx,`UPDATE users SET payout_password_failures=payout_password_failures+1 WHERE id=$1`,a.ID);e!=nil{return out,e};if a.PasswordFailures+1>=5{if e=s.block(ctx,tx,a);e!=nil{return out,e}}
  if e=tx.Commit(ctx);e!=nil{return out,e};return out,&ledger.Error{Status:401,Code:"invalid_password",Message:"Invalid password"}
 }
 if _,e=tx.Exec(ctx,`UPDATE users SET payout_password_failures=0 WHERE id=$1`,a.ID);e!=nil{return out,e}
 // Cancel prior challenges for this exact action to avoid parallel valid codes.
 if _,e=tx.Exec(ctx,`UPDATE otp_challenges SET status='cancelled',action_payload=NULL WHERE user_id=$1 AND action=$2 AND beneficiary=$3 AND status='pending'`,a.ID,b.Action,b.Beneficiary);e!=nil{return out,e}
 out,e=s.issue(ctx,tx,a,session,b,channel);if e!=nil{return out,e};return out,tx.Commit(ctx)
}
func(s Service) load(ctx context.Context,tx pgx.Tx,a actor,session,id string)(stored,Binding,error){
 var c stored;var b Binding;if !ledger.ValidID(id){return c,b,ledger.Bad("Invalid challenge ID")}
 e:=tx.QueryRow(ctx,`SELECT id::text,user_id::text,session_id::text,action,beneficiary,channel,status,binding_hash,code_hmac,action_payload,attempts,expires_at,last_sent_at FROM otp_challenges WHERE id=$1 AND user_id=$2 AND session_id=$3 FOR UPDATE`,id,a.ID,session).Scan(&c.ID,&c.User,&c.Session,&c.Action,&c.Beneficiary,&c.Channel,&c.Status,&c.Hash,&c.Code,&c.Payload,&c.Attempts,&c.Expires,&c.Sent)
 if errors.Is(e,pgx.ErrNoRows){return c,b,ledger.NotFound()};if e!=nil{return c,b,e};if c.Status!="pending"||!time.Now().Before(c.Expires){return c,b,ledger.Conflict("Code expired or no longer valid. Request a new code.")}
 raw,e:=cryptox.Open(s.Auth.Config.DataKey,c.Payload,"otp:"+id+":binding");if e!=nil{return c,b,e};if e=json.Unmarshal([]byte(raw),&b);e!=nil{return c,b,e}
 _,digest,e:=s.digest(a.ID,session,id,b);if e!=nil{return c,b,e};if !hmac.Equal(digest,c.Hash)||b.Action!=c.Action||b.Beneficiary!=c.Beneficiary||!rbac.Allows(a.Role,permission(b)){return c,b,ledger.Forbidden()};return c,b,nil
}
func(s Service) Resend(ctx context.Context,u auth.User,session,id,channel string)(Challenge,error){
 var out Challenge;tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return out,e};defer tx.Rollback(context.Background());a,e:=s.LockActor(ctx,tx,u,session);if e!=nil{return out,e}
 old,b,e:=s.load(ctx,tx,a,session,id);if e!=nil{return out,e};now:=time.Now();if now.Before(old.Sent.Add(time.Minute)){
  // An SMS that has not been sent can switch to email after 30 seconds.
  if old.Channel!="sms"||channel!="email"||now.Before(old.Sent.Add(30*time.Second)){return out,&ledger.Error{Status:429,Code:"otp_resend_wait",Message:"Wait before requesting another code"}}
  var sent bool;e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM sms_messages WHERE otp_challenge_id=$1 AND status IN ('sent','delivered'))`,id).Scan(&sent);if e!=nil{return out,e};if sent{return out,&ledger.Error{Status:429,Code:"otp_resend_wait",Message:"Wait 60 seconds before requesting another code"}}
 }
 if channel==""{channel=old.Channel}
 if _,e=tx.Exec(ctx,`UPDATE otp_challenges SET status='cancelled',action_payload=NULL WHERE id=$1`,id);e!=nil{return out,e}
 out,e=s.issue(ctx,tx,a,session,b,channel);if e!=nil{return out,e};return out,tx.Commit(ctx)
}
// Confirm executes the caller's validated financial mutation in the same
// transaction as OTP consumption. A failed mutation rolls back OTP consumption.
// The callback must recheck the current account, beneficiary, fee, amount and
// idempotency key under the institution lock before changing any financial row.
// No provider network call should occur inside the callback.
func(s Service) Confirm(ctx context.Context,u auth.User,session,id,code string,apply func(pgx.Tx,Binding)error)error{
 tx,e:=s.Auth.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background());a,e:=s.LockActor(ctx,tx,u,session);if e!=nil{return e}
 c,b,e:=s.load(ctx,tx,a,session,id);if e!=nil{return e};if !has(s.available(a,time.Now()),c.Channel){return ledger.Forbidden()}
 valid:=len(code)==6;for _,r:=range code{if r<'0'||r>'9'{valid=false}}
 if !valid||!hmac.Equal(s.codeDigest(id,code,c.Hash),c.Code){
  status:="pending";if c.Attempts+1>=5{status="failed"}
  if _,e=tx.Exec(ctx,`UPDATE otp_challenges SET attempts=attempts+1,status=$2,action_payload=CASE WHEN $2='failed' THEN NULL ELSE action_payload END WHERE id=$1`,id,status);e!=nil{return e}
  // Count consecutive failed code entries (stricter than waiting for three
  // fully exhausted challenges). Successful confirmation resets the counter.
  if _,e=tx.Exec(ctx,`UPDATE users SET payout_code_failures=payout_code_failures+1 WHERE id=$1`,a.ID);e!=nil{return e};if a.CodeFailures+1>=3{if e=s.block(ctx,tx,a);e!=nil{return e}}
  if e=tx.Commit(ctx);e!=nil{return e};return &ledger.Error{Status:400,Code:"invalid_code",Message:"Invalid confirmation code"}
 }
 if apply==nil{return errors.New("financial confirmation handler required")}
 if e=apply(tx,b);e!=nil{return e}
 if _,e=tx.Exec(ctx,`UPDATE otp_challenges SET status='used',used_at=now(),action_payload=NULL WHERE id=$1`,id);e!=nil{return e}
 if _,e=tx.Exec(ctx,`UPDATE users SET payout_code_failures=0,payout_password_failures=0 WHERE id=$1`,a.ID);e!=nil{return e};return tx.Commit(ctx)
}
