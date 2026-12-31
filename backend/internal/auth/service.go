package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"ledgify/backend/internal/config"
	"ledgify/backend/internal/cryptox"
	"ledgify/backend/internal/rbac"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrCredentials = errors.New("invalid credentials or session")
var ErrPassword = errors.New("password must be different and contain 12 to 1024 bytes")

type User struct {
	ID string `json:"id"`
	InstitutionID string `json:"institutionId"`
	Name string `json:"name"`
	Email string `json:"email"`
	Role rbac.Role `json:"role"`
	Program string `json:"program"`
	YearLevel string `json:"yearLevel"`
	Status string `json:"status"`
	MustChangePassword bool `json:"mustChangePassword"`
}

type Tokens struct {
	AccessToken string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	User User `json:"user"`
}

type Service struct { DB *pgxpool.Pool; Config config.Config }

const columns = "id::text,institution_id::text,name,email,role,program,year_level,status,must_change_password"

func scan(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID,&u.InstitutionID,&u.Name,&u.Email,&u.Role,&u.Program,&u.YearLevel,&u.Status,&u.MustChangePassword)
	return u, err
}

func (s Service) Bootstrap(ctx context.Context) error {
	tx, err := s.DB.Begin(ctx); if err != nil { return err }; defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx,"SELECT pg_advisory_xact_lock(883201)"); err != nil { return err }
	var exists bool
	if err = tx.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM users WHERE role='admin')").Scan(&exists); err != nil { return err }
	if !exists {
		hash, err := HashPassword(s.Config.AdminPassword); if err != nil { return err }
		var id, institution string
		err = tx.QueryRow(ctx,`INSERT INTO users(institution_id,name,email,role,password_hash,must_change_password)
			SELECT id,'School Admin',$1,'admin',$2,true FROM institutions ORDER BY id LIMIT 1 RETURNING id::text,institution_id::text`,s.Config.AdminEmail,hash).Scan(&id,&institution)
		if err != nil { return err }
		if s.Config.AdminPhone != "" {
			phone, err := cryptox.Seal(s.Config.DataKey,s.Config.AdminPhone,"users:"+id+":phone"); if err != nil { return err }
			if _,err = tx.Exec(ctx,"UPDATE users SET phone=$2,phone_lookup=$3 WHERE id=$1",id,phone,cryptox.Lookup(s.Config.LookupKey,"phone",s.Config.AdminPhone)); err != nil { return err }
		}
		if _,err = tx.Exec(ctx,"INSERT INTO audit_logs(institution_id,actor_id,action,entity_id) VALUES($1,$2,'auth.bootstrap',$2)",institution,id); err != nil { return err }
	}
	return tx.Commit(ctx)
}

func (s Service) issue(ctx context.Context, tx pgx.Tx, u User, family string) (Tokens,error) {
	var t Tokens
	var id string
	b := make([]byte,32); if _,err:=rand.Read(b); err!=nil { return t,err }
	t.RefreshToken=base64.RawURLEncoding.EncodeToString(b)
	h:=sha256.Sum256([]byte(t.RefreshToken)); now:=time.Now().UTC()
	err:=tx.QueryRow(ctx,`INSERT INTO sessions(user_id,family_id,token_hash,expires_at) VALUES($1,COALESCE(NULLIF($2,'')::uuid,gen_random_uuid()),$3,$4) RETURNING id::text`,u.ID,family,h[:],now.Add(s.Config.RefreshTTL)).Scan(&id)
	if err!=nil { return t,err }
	claims:=jwt.RegisteredClaims{Issuer:"ledgify",Subject:u.ID,ID:id,IssuedAt:jwt.NewNumericDate(now),ExpiresAt:jwt.NewNumericDate(now.Add(s.Config.AccessTTL)),Audience:jwt.ClaimStrings{"ledgify-api"}}
	t.AccessToken,err=jwt.NewWithClaims(jwt.SigningMethodHS256,claims).SignedString([]byte(s.Config.JWTSecret));t.User=u
	return t,err
}

// Serialize auth mutations for each user by locking their row before sessions.
func (s Service) Login(ctx context.Context,email,password string)(Tokens,error) {
	var t Tokens; var u User; var hash string
	if len(email)>254 || len(password)>1024 { return t,ErrCredentials }
	tx,err:=s.DB.Begin(ctx);if err!=nil{return t,err};defer tx.Rollback(ctx)
	err=tx.QueryRow(ctx,"SELECT "+columns+",password_hash FROM users WHERE email=$1 AND status='active' AND deleted_at IS NULL FOR UPDATE",strings.ToLower(strings.TrimSpace(email))).Scan(&u.ID,&u.InstitutionID,&u.Name,&u.Email,&u.Role,&u.Program,&u.YearLevel,&u.Status,&u.MustChangePassword,&hash)
	if errors.Is(err,pgx.ErrNoRows) {
		// Perform equivalent Argon2 work for missing accounts.
		VerifyPassword(password,"argon2id$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")
		return t,ErrCredentials
	}
	if err!=nil{return t,err}
	if !VerifyPassword(password,hash){return t,ErrCredentials}
	t,err=s.issue(ctx,tx,u,"");if err!=nil{return t,err}
	if _,err=tx.Exec(ctx,"INSERT INTO audit_logs(institution_id,actor_id,action) VALUES($1,$2,'auth.login')",u.InstitutionID,u.ID);err!=nil{return t,err}
	return t,tx.Commit(ctx)
}

func (s Service) Refresh(ctx context.Context, token string)(Tokens,error) {
	var t Tokens
	if len(token)!=43 { return t,ErrCredentials }
	h:=sha256.Sum256([]byte(token));tx,err:=s.DB.Begin(ctx);if err!=nil{return t,err};defer tx.Rollback(ctx)
	var user string
	err=tx.QueryRow(ctx,"SELECT user_id::text FROM sessions WHERE token_hash=$1",h[:]).Scan(&user)
	if errors.Is(err,pgx.ErrNoRows){return t,ErrCredentials};if err!=nil{return t,err}
	u,err:=scan(tx.QueryRow(ctx,"SELECT "+columns+" FROM users WHERE id=$1 FOR UPDATE",user));if err!=nil{return t,err}
	var id,family string;var used,revoked bool;var expires time.Time
	err=tx.QueryRow(ctx,"SELECT id::text,family_id::text,used_at IS NOT NULL,revoked_at IS NOT NULL,expires_at FROM sessions WHERE token_hash=$1 AND user_id=$2 FOR UPDATE",h[:],user).Scan(&id,&family,&used,&revoked,&expires)
	if errors.Is(err,pgx.ErrNoRows){return t,ErrCredentials};if err!=nil{return t,err}
	if used {
		if _,err=tx.Exec(ctx,"UPDATE sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE family_id=$1 AND user_id=$2",family,user);err!=nil{return t,err}
		if _,err=tx.Exec(ctx,"INSERT INTO audit_logs(institution_id,actor_id,action) VALUES($1,$2,'auth.refresh_reuse')",u.InstitutionID,u.ID);err!=nil{return t,err}
		if err=tx.Commit(ctx);err!=nil{return t,err};return t,ErrCredentials
	}
	if revoked || !time.Now().Before(expires) || u.Status!="active" { return t,ErrCredentials }
	var active bool
	if err=tx.QueryRow(ctx,"SELECT deleted_at IS NULL FROM users WHERE id=$1",user).Scan(&active);err!=nil{return t,err};if !active{return t,ErrCredentials}
	if _,err=tx.Exec(ctx,"UPDATE sessions SET used_at=now() WHERE id=$1",id);err!=nil{return t,err}
	t,err=s.issue(ctx,tx,u,family);if err!=nil{return t,err};return t,tx.Commit(ctx)
}

func (s Service) Authenticate(ctx context.Context,token string)(User,string,error) {
	if len(token)>4096{return User{},"",ErrCredentials}
	var c jwt.RegisteredClaims
	parsed,err:=jwt.ParseWithClaims(token,&c,func(t *jwt.Token)(any,error){return []byte(s.Config.JWTSecret),nil},jwt.WithValidMethods([]string{"HS256"}),jwt.WithIssuer("ledgify"),jwt.WithAudience("ledgify-api"),jwt.WithExpirationRequired(),jwt.WithIssuedAt())
	if err!=nil||parsed==nil||!parsed.Valid||c.Subject==""||c.ID==""{return User{},"",ErrCredentials}
	u,err:=scan(s.DB.QueryRow(ctx,"SELECT "+columns+" FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL AND EXISTS(SELECT 1 FROM sessions WHERE id=$2 AND user_id=$1 AND revoked_at IS NULL AND used_at IS NULL AND expires_at>now())",c.Subject,c.ID))
	if errors.Is(err,pgx.ErrNoRows){return User{},"",ErrCredentials};if err!=nil{return User{},"",err}
	if !rbac.Valid(u.Role){return User{},"",ErrCredentials};return u,c.ID,nil
}

func (s Service) Logout(ctx context.Context,id string) error {
	tx,err:=s.DB.Begin(ctx);if err!=nil{return err};defer tx.Rollback(ctx)
	var user,institution string
	err=tx.QueryRow(ctx,"SELECT id::text,institution_id::text FROM users WHERE id=(SELECT user_id FROM sessions WHERE id=$1) FOR UPDATE",id).Scan(&user,&institution)
	if errors.Is(err,pgx.ErrNoRows){return ErrCredentials};if err!=nil{return err}
	if _,err=tx.Exec(ctx,"UPDATE sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE family_id=(SELECT family_id FROM sessions WHERE id=$1) AND user_id=$2",id,user);err!=nil{return err}
	if _,err=tx.Exec(ctx,"INSERT INTO audit_logs(institution_id,actor_id,action) VALUES($1,$2,'auth.logout')",institution,user);err!=nil{return err}
	return tx.Commit(ctx)
}

func (s Service) ChangePassword(ctx context.Context,u User,sessionID,old,newPassword string)(Tokens,error) {
	var t Tokens
	if len(newPassword)<12||len(newPassword)>1024||old==newPassword{return t,ErrPassword}
	tx,err:=s.DB.Begin(ctx);if err!=nil{return t,err};defer tx.Rollback(ctx)
	var stored string
	err=tx.QueryRow(ctx,"SELECT password_hash FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL FOR UPDATE",u.ID).Scan(&stored)
	if errors.Is(err,pgx.ErrNoRows){return t,ErrCredentials};if err!=nil{return t,err}
	var active bool
	if err=tx.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM sessions WHERE id=$1 AND user_id=$2 AND used_at IS NULL AND revoked_at IS NULL AND expires_at>now())",sessionID,u.ID).Scan(&active);err!=nil{return t,err}
	if !active||!VerifyPassword(old,stored){return t,ErrCredentials}
	if VerifyPassword(newPassword,stored){return t,ErrPassword}
	hash,err:=HashPassword(newPassword);if err!=nil{return t,err}
	if _,err=tx.Exec(ctx,"UPDATE users SET password_hash=$2,must_change_password=false,version=version+1,updated_at=now() WHERE id=$1",u.ID,hash);err!=nil{return t,err}
	if _,err=tx.Exec(ctx,"UPDATE sessions SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1",u.ID);err!=nil{return t,err}
	u,err=scan(tx.QueryRow(ctx,"SELECT "+columns+" FROM users WHERE id=$1",u.ID));if err!=nil{return t,err}
	t,err=s.issue(ctx,tx,u,"");if err!=nil{return t,err}
	if _,err=tx.Exec(ctx,"INSERT INTO audit_logs(institution_id,actor_id,action) VALUES($1,$2,'auth.password_changed')",u.InstitutionID,u.ID);err!=nil{return t,err}
	return t,tx.Commit(ctx)
}
