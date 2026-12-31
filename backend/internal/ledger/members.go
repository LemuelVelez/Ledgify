package ledger

import (
 "context"
 "net/mail"
 "strings"
 "time"
 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/rbac"
 "github.com/jackc/pgx/v5"
)

type Member struct {
 auth.User
 Phone string `json:"phone"`; SMSOptIn bool `json:"smsOptIn"`; Version int64 `json:"version"`; UpdatedAt time.Time `json:"updatedAt"`; DeletedAt *time.Time `json:"deletedAt"`
}
type MemberInput struct {
 Name string `json:"name"`; Email string `json:"email"`; Role rbac.Role `json:"role"`; Program string `json:"program"`; YearLevel string `json:"yearLevel"`; Status string `json:"status"`; Phone string `json:"phone"`; SMSOptIn bool `json:"smsOptIn"`; TemporaryPassword string `json:"temporaryPassword,omitempty"`; Version int64 `json:"version"`
}
const memberCols=`id::text,institution_id::text,name,email,role,program,year_level,status,must_change_password,phone,sms_opt_in,version,updated_at,deleted_at`
func(s Service) scanMember(row pgx.Row)(Member,error){
 var m Member;var encrypted []byte
 err:=row.Scan(&m.ID,&m.InstitutionID,&m.Name,&m.Email,&m.Role,&m.Program,&m.YearLevel,&m.Status,&m.MustChangePassword,&encrypted,&m.SMSOptIn,&m.Version,&m.UpdatedAt,&m.DeletedAt);if err!=nil{return m,err}
 if len(encrypted)>0{m.Phone,err=cryptox.Open(s.Auth.Config.DataKey,encrypted,"users:"+m.ID+":phone")};return m,err
}
func(m *MemberInput) validate()error{
 m.Name=strings.TrimSpace(m.Name);m.Email=strings.ToLower(strings.TrimSpace(m.Email));m.YearLevel=strings.TrimSpace(m.YearLevel)
 a,e:=mail.ParseAddress(m.Email);if e!=nil||a.Address!=m.Email||len(m.Email)>254||!validText(m.Name,200)||!rbac.Valid(m.Role)||!validProgram(m.Program)||!validText(m.YearLevel,100){return Bad("Invalid member details")}
 if m.Status!="active"&&m.Status!="inactive"{return Bad("Invalid member status")}
 m.Phone,e=cryptox.NormalizePhone(m.Phone);if e!=nil{return Bad("Invalid phone number")};if m.Phone==""&&m.SMSOptIn{return Bad("SMS opt-in requires a phone number")};return nil
}
const memberScope=`institution_id=$1 AND deleted_at IS NULL AND ($2='admin' OR ($2='bursar' AND role='payer') OR ($2='payer' AND id=$3))`
func(s Service) Members(ctx context.Context,u auth.User,page Page)([]Member,error){
 if e:=Permit(u,"members.read");e!=nil{return nil,e};if e:=page.Validate();e!=nil{return nil,e}
 rows,e:=s.Auth.DB.Query(ctx,`SELECT `+memberCols+` FROM users WHERE `+memberScope+` ORDER BY name,id LIMIT $4 OFFSET $5`,u.InstitutionID,string(u.Role),u.ID,page.Limit,page.Offset);if e!=nil{return nil,e};defer rows.Close();out:=[]Member{}
 for rows.Next(){m,e:=s.scanMember(rows);if e!=nil{return nil,e};out=append(out,m)};return out,rows.Err()
}
func(s Service) Member(ctx context.Context,u auth.User,id string)(Member,error){if e:=Permit(u,"members.read");e!=nil{return Member{},e};if e:=requireID(id);e!=nil{return Member{},e};m,e:=s.scanMember(s.Auth.DB.QueryRow(ctx,`SELECT `+memberCols+` FROM users WHERE `+memberScope+` AND id=$4`,u.InstitutionID,string(u.Role),u.ID,id));return m,Translate(e)}
func(s Service) phoneFields(id,phone string)([]byte,[]byte,error){if phone==""{return nil,nil,nil};b,e:=cryptox.Seal(s.Auth.Config.DataKey,phone,"users:"+id+":phone");if e!=nil{return nil,nil,e};return b,cryptox.Lookup(s.Auth.Config.LookupKey,"phone",phone),nil}
func(s Service) CreateMember(ctx context.Context,u auth.User,session string,in MemberInput)(m Member,err error){
 if in.Status==""{in.Status="active"};if err=in.validate();err!=nil{return};if len(in.TemporaryPassword)<12||len(in.TemporaryPassword)>1024{return m,Bad("Temporary password must contain 12 to 1024 bytes")}
 if err=Permit(u,"members.write");err!=nil{return};hash,e:=auth.HashPassword(in.TemporaryPassword);if e!=nil{return m,e}
 err=s.write(ctx,u,session,"members.write",func(tx pgx.Tx)error{
 var id string;if e:=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&id);e!=nil{return e}
 encrypted,lookup,e:=s.phoneFields(id,in.Phone);if e!=nil{return e}
 m,e=s.scanMember(tx.QueryRow(ctx,`INSERT INTO users(id,institution_id,name,email,role,program,year_level,status,phone,phone_lookup,sms_opt_in,password_hash,must_change_password,phone_changed_at,email_changed_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,true,CASE WHEN $9::bytea IS NULL THEN NULL ELSE now() END,now()) RETURNING `+memberCols,id,u.InstitutionID,in.Name,in.Email,in.Role,in.Program,in.YearLevel,in.Status,encrypted,lookup,in.SMSOptIn,hash));if e!=nil{return e};return memberChanged(ctx,tx,u,m,"member.created")});return
}
func(s Service) UpdateMember(ctx context.Context,u auth.User,session,id string,in MemberInput)(m Member,err error){
 if err=requireID(id);err!=nil{return};if err=in.validate();err!=nil{return};if in.TemporaryPassword!=""{return m,Bad("Password changes require the password-change endpoint")}
 err=s.write(ctx,u,session,"members.write",func(tx pgx.Tx)error{
 old,e:=s.scanMember(tx.QueryRow(ctx,`SELECT `+memberCols+` FROM users WHERE id=$1 AND institution_id=$2 AND deleted_at IS NULL FOR UPDATE`,id,u.InstitutionID));if e!=nil{return e};if e=expectVersion(in.Version,old.Version);e!=nil{return e}
 encrypted,lookup,e:=s.phoneFields(id,in.Phone);if e!=nil{return e}
 m,e=s.scanMember(tx.QueryRow(ctx,`UPDATE users SET name=$3,email=$4,role=$5,program=$6,year_level=$7,status=$8,phone=$9,phone_lookup=$10,sms_opt_in=$11,phone_changed_at=CASE WHEN $12 THEN now() ELSE phone_changed_at END,email_changed_at=CASE WHEN $13 THEN now() ELSE email_changed_at END,version=version+1,updated_at=now() WHERE id=$1 AND institution_id=$2 RETURNING `+memberCols,id,u.InstitutionID,in.Name,in.Email,in.Role,in.Program,in.YearLevel,in.Status,encrypted,lookup,in.SMSOptIn,in.Phone!=old.Phone,in.Email!=old.Email));if e!=nil{return e}
 if old.Role!=m.Role||old.Status!=m.Status||old.Email!=m.Email||old.Phone!=m.Phone {if _,e=tx.Exec(ctx,`UPDATE sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1`,id);e!=nil{return e}}
 // Old-contact notifications are durable jobs. The worker introduced with SMS
 // and email delivery must decrypt this payload and erase it after delivery.
 if old.Email!=m.Email||old.Phone!=m.Phone {
  if e=s.queueContactChange(ctx,tx,old,m);e!=nil{return e}
 }
 return memberChanged(ctx,tx,u,m,"member.updated")});return
}
func(s Service) DeactivateMember(ctx context.Context,u auth.User,session,id string,version int64)(m Member,err error){
 if err=requireID(id);err!=nil{return};err=s.write(ctx,u,session,"members.write",func(tx pgx.Tx)error{
 old,e:=s.scanMember(tx.QueryRow(ctx,`SELECT `+memberCols+` FROM users WHERE id=$1 AND institution_id=$2 AND deleted_at IS NULL FOR UPDATE`,id,u.InstitutionID));if e!=nil{return e};if e=expectVersion(version,old.Version);e!=nil{return e};if old.Status=="inactive"{m=old;return nil}
 m,e=s.scanMember(tx.QueryRow(ctx,`UPDATE users SET status='inactive',version=version+1,updated_at=now() WHERE id=$1 AND institution_id=$2 RETURNING `+memberCols,id,u.InstitutionID));if e!=nil{return e};if _,e=tx.Exec(ctx,`UPDATE sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1`,id);e!=nil{return e};return memberChanged(ctx,tx,u,m,"member.deactivated")});return
}
func memberChanged(ctx context.Context,tx pgx.Tx,u auth.User,m Member,action string)error{
 if e:=Audit(ctx,tx,u,action,m.ID);e!=nil{return e}
 // Do not store decrypted phone numbers in the change log. Sync may fetch
 // current contact details through the role-scoped member repository.
 m.Phone="";payer:="";if m.Role==rbac.Payer{payer=m.ID};return AppendChange(ctx,tx,u.InstitutionID,"member",m.ID,payer,m.Version,m)
}
func(s Service) queueContactChange(ctx context.Context,tx pgx.Tx,old,new Member)error{
 var id string;if e:=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&id);e!=nil{return e}
 // JSON is constructed in PostgreSQL only from encrypted values. The old
 // destinations are never stored as plaintext in the jobs table.
 email,e:=cryptox.Seal(s.Auth.Config.DataKey,old.Email,"jobs:"+id+":email");if e!=nil{return e};phone,e:=cryptox.Seal(s.Auth.Config.DataKey,old.Phone,"jobs:"+id+":phone");if e!=nil{return e}
 _,e=tx.Exec(ctx,`INSERT INTO jobs(id,kind,payload,priority) VALUES($1,'contact_changed',jsonb_build_object('userId',$2::text,'email',encode($3::bytea,'base64'),'phone',encode($4::bytea,'base64')),50)`,id,new.ID,email,phone);return e
}
