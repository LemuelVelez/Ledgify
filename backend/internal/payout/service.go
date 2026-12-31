package payout

import (
 "context"
 "encoding/json"
 "errors"
 "regexp"
 "strings"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/mail"
 "ledgify/backend/internal/otp"
 "ledgify/backend/internal/paymongo"
 "ledgify/backend/internal/rbac"
 "ledgify/backend/internal/sms"
 "github.com/jackc/pgx/v5"
)
type Service struct{Auth auth.Service}
func(s Service) client()paymongo.Client{return paymongo.Client{Key:s.Auth.Config.PayMongoKey}}
func(s Service) codes()otp.Service{return otp.Service{Auth:s.Auth}}
func unavailable()error{return &ledger.Error{Status:503,Code:"provider_unavailable",Message:"PayMongo is unavailable or returned an unsupported response"}}
func canRead(u auth.User,b string)bool{return ledger.Permit(u,"payouts.read")==nil&&(b=="school"||b=="platform"&&u.Role==rbac.Admin)}
func(s Service) enabled()error{if s.Auth.Config.WalletAccountNumber==""{return &ledger.Error{Status:503,Code:"payout_disabled",Message:"Payouts are disabled until a PayMongo wallet is configured"}};return nil}
type queryer interface{QueryRow(context.Context,string,...any)pgx.Row;Query(context.Context,string,...any)(pgx.Rows,error)}
type Account struct{ ID string `json:"id"`; Beneficiary string `json:"beneficiary"`; Type string `json:"type"`; InstitutionName string `json:"institutionName"`; BIC string `json:"bic"`; Name string `json:"accountName"`; LastFour string `json:"lastFour"`; Status string `json:"status"`; Version int64 `json:"version"`; UpdatedAt time.Time `json:"updatedAt"`; number []byte }
const accountFields=`id::text,beneficiary,type,institution_name,bic,account_name,account_last_four,status,version,updated_at,account_number`
func scanAccount(r pgx.Row)(Account,error){var a Account;e:=r.Scan(&a.ID,&a.Beneficiary,&a.Type,&a.InstitutionName,&a.BIC,&a.Name,&a.LastFour,&a.Status,&a.Version,&a.UpdatedAt,&a.number);return a,e}
func account(ctx context.Context,q queryer,inst,b,status string)(Account,error){return scanAccount(q.QueryRow(ctx,`SELECT `+accountFields+` FROM payout_accounts WHERE institution_id=$1 AND beneficiary=$2 AND status=$3 AND deleted_at IS NULL`,inst,b,status))}
func(s Service) Accounts(ctx context.Context,u auth.User,b string)([]Account,error){if !canRead(u,b){return nil,ledger.Forbidden()};rows,e:=s.Auth.DB.Query(ctx,`SELECT `+accountFields+` FROM payout_accounts WHERE institution_id=$1 AND beneficiary=$2 AND status IN ('active','pending') AND deleted_at IS NULL ORDER BY status`,u.InstitutionID,b);if e!=nil{return nil,e};defer rows.Close();out:=[]Account{};for rows.Next(){a,e:=scanAccount(rows);if e!=nil{return nil,e};out=append(out,a)};return out,rows.Err()}
func(s Service) Institutions(ctx context.Context,u auth.User)(map[string][]json.RawMessage,error){if e:=ledger.Permit(u,"payouts.read");e!=nil{return nil,e};out:=map[string][]json.RawMessage{};for _,rail:=range []string{"instapay","pesonet"}{v,e:=s.client().Institutions(ctx,rail);if e!=nil{return nil,unavailable()};out[rail]=v};return out,nil}
type AccountInput struct{Type string `json:"type"`; InstitutionName string `json:"institutionName"`; BIC string `json:"bic"`; Name string `json:"accountName"`; Number string `json:"accountNumber"`; Password string `json:"password"`; Channel string `json:"channel"`}
type proposal struct{Type,InstitutionName,BIC,Name,Number,ActiveID,PendingID string;ActiveVersion,PendingVersion int64}
var digits=regexp.MustCompile(`^[0-9]{4,34}$`)
var bicPattern=regexp.MustCompile(`^[A-Z0-9]{8}([A-Z0-9]{3})?$`)
func snapshot(ctx context.Context,q queryer,inst,b string)(proposal,error){var p proposal;for _,status:=range []string{"active","pending"}{a,e:=account(ctx,q,inst,b,status);if errors.Is(e,pgx.ErrNoRows){continue};if e!=nil{return p,e};if status=="active"{p.ActiveID=a.ID;p.ActiveVersion=a.Version}else{p.PendingID=a.ID;p.PendingVersion=a.Version}};return p,nil}
func sameSnapshot(a,b proposal)bool{return a.ActiveID==b.ActiveID&&a.ActiveVersion==b.ActiveVersion&&a.PendingID==b.PendingID&&a.PendingVersion==b.PendingVersion}
func(s Service) PrepareAccount(ctx context.Context,u auth.User,session,b string,in AccountInput)(otp.Challenge,error){
 action,perm:="account_set","payout_accounts.platform.write";if b=="school"{action,perm="account_submit","payout_accounts.school.submit"}else if b!="platform"{return otp.Challenge{},ledger.Bad("Invalid beneficiary")};if e:=ledger.Permit(u,perm);e!=nil{return otp.Challenge{},e}
 in.Number=strings.TrimSpace(in.Number);in.BIC=strings.ToUpper(strings.TrimSpace(in.BIC));in.Name=strings.TrimSpace(in.Name);in.InstitutionName=strings.TrimSpace(in.InstitutionName)
 if in.Type=="ewallet"{phone,e:=cryptox.NormalizePhone(in.Number);if e!=nil||!strings.HasPrefix(phone,"+639")||len(phone)!=13{return otp.Challenge{},ledger.Bad("Enter a Philippine registered mobile number")};if !strings.HasPrefix(in.Number,"09"){return otp.Challenge{},ledger.Bad("Enter the registered e-wallet number in 09XXXXXXXXX format")}}
 if (in.Type!="bank"&&in.Type!="ewallet")||!digits.MatchString(in.Number)||!bicPattern.MatchString(in.BIC)||len(in.Name)<1||len(in.Name)>150||len(in.InstitutionName)<1||len(in.InstitutionName)>150||strings.ContainsAny(in.Name+in.InstitutionName,"\r\n\x00"){return otp.Challenge{},ledger.Bad("Invalid account details")}
 lists,e:=s.Institutions(ctx,u);if e!=nil{return otp.Challenge{},e};if !paymongo.ContainsInstitution(lists["instapay"],in.BIC)&&!paymongo.ContainsInstitution(lists["pesonet"],in.BIC){return otp.Challenge{},ledger.Bad("Institution is not supported")}
 p,e:=snapshot(ctx,s.Auth.DB,u.InstitutionID,b);if e!=nil{return otp.Challenge{},e};p.Type=in.Type;p.InstitutionName=in.InstitutionName;p.BIC=in.BIC;p.Name=in.Name;p.Number=in.Number;raw,e:=json.Marshal(p);if e!=nil{return otp.Challenge{},e}
 return s.codes().Prepare(ctx,u,session,in.Password,in.Channel,otp.Binding{Action:action,Beneficiary:b,AccountID:p.ActiveID,AccountVersion:p.ActiveVersion,Destination:in.InstitutionName+" ending "+in.Number[len(in.Number)-4:],Payload:raw})
}
func(s Service) PrepareApproval(ctx context.Context,u auth.User,session,id,password,channel string)(otp.Challenge,error){if e:=ledger.Permit(u,"payout_accounts.school.approve");e!=nil{return otp.Challenge{},e};a,e:=account(ctx,s.Auth.DB,u.InstitutionID,"school","pending");if e!=nil{return otp.Challenge{},ledger.Translate(e)};if a.ID!=id{return otp.Challenge{},ledger.Conflict("School account changed")};p,e:=snapshot(ctx,s.Auth.DB,u.InstitutionID,"school");if e!=nil{return otp.Challenge{},e};raw,e:=json.Marshal(p);if e!=nil{return otp.Challenge{},e};return s.codes().Prepare(ctx,u,session,password,channel,otp.Binding{Action:"account_approve",Beneficiary:"school",AccountID:a.ID,AccountVersion:a.Version,Destination:a.InstitutionName+" ending "+a.LastFour,Payload:raw})}
func(s Service) ConfirmAccount(ctx context.Context,u auth.User,session,b,action,id,code string)(Account,error){var out Account;e:=s.codes().Confirm(ctx,u,session,id,code,func(tx pgx.Tx,bind otp.Binding)error{
 if bind.Action!=action||bind.Beneficiary!=b{return ledger.Forbidden()};var p proposal;if e:=json.Unmarshal(bind.Payload,&p);e!=nil{return e};current,e:=snapshot(ctx,tx,u.InstitutionID,b);if e!=nil{return e};if !sameSnapshot(p,current){return ledger.Conflict("Account changed. Request a new code")}
 if action=="account_approve"{if p.PendingID!=bind.AccountID||p.PendingVersion!=bind.AccountVersion{return ledger.Conflict("Pending account changed")};if _,e=tx.Exec(ctx,`UPDATE payout_accounts SET status='superseded',version=version+1,updated_at=now() WHERE institution_id=$1 AND beneficiary=$2 AND status='active'`,u.InstitutionID,b);e!=nil{return e};out,e=scanAccount(tx.QueryRow(ctx,`UPDATE payout_accounts SET status='active',approved_by=$2,version=version+1,updated_at=now() WHERE id=$1 RETURNING `+accountFields,p.PendingID,u.ID));if e!=nil{return e}
 }else{status:="active";if action=="account_submit"{status="pending"};if _,e=tx.Exec(ctx,`UPDATE payout_accounts SET status='superseded',version=version+1,updated_at=now() WHERE institution_id=$1 AND beneficiary=$2 AND status=$3`,u.InstitutionID,b,status);e!=nil{return e};var newID string;if e=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&newID);e!=nil{return e};encrypted,e:=cryptox.Seal(s.Auth.Config.DataKey,p.Number,"payout_accounts:"+newID+":number");if e!=nil{return e};out,e=scanAccount(tx.QueryRow(ctx,`INSERT INTO payout_accounts(id,institution_id,beneficiary,type,institution_name,bic,account_name,account_number,account_last_four,status,submitted_by,approved_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,CASE WHEN $10='active' THEN $11::uuid ELSE NULL END) RETURNING `+accountFields,newID,u.InstitutionID,b,p.Type,p.InstitutionName,p.BIC,p.Name,encrypted,p.Number[len(p.Number)-4:],status,u.ID));if e!=nil{return e}}
 if e=ledger.Audit(ctx,tx,u,"payout."+action,out.ID);e!=nil{return e};return s.notice(ctx,tx,u.InstitutionID,"","account_change","Ledgify: "+b+" payout account "+out.Status+" (ending "+out.LastFour+"). Contact the school if unexpected.")
 });return out,e}
func(s Service) notice(ctx context.Context,tx pgx.Tx,inst,user,kind,text string)error{
 rows,e:=tx.Query(ctx,`SELECT id::text,email,phone,sms_opt_in FROM users WHERE institution_id=$1 AND status='active' AND deleted_at IS NULL AND (($2='' AND role IN ('admin','bursar')) OR id=NULLIF($2,'')::uuid)`,inst,user);if e!=nil{return e};type contact struct{id,email string;phone []byte;opted bool};var all []contact;for rows.Next(){var a contact;if e=rows.Scan(&a.id,&a.email,&a.phone,&a.opted);e!=nil{rows.Close();return e};all=append(all,a)};e=rows.Err();rows.Close();if e!=nil{return e};for _,a:=range all{if a.opted&&len(a.phone)>0{phone,e:=cryptox.Open(s.Auth.Config.DataKey,a.phone,"users:"+a.id+":phone");if e!=nil{return e};if _,e=sms.Queue(ctx,tx,s.Auth.Config,sms.Message{InstitutionID:inst,UserID:a.id,Kind:kind,Recipient:phone,Body:text});e!=nil{return e}};if user!=""{if e=mail.Queue(ctx,tx,s.Auth.Config,a.email,"Ledgify payout notice",text,"",nil,30);e!=nil{return e}}};return nil
}
