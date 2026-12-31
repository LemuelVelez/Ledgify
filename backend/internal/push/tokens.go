package push

import (
 "context"
 "encoding/hex"
 "errors"
 "strings"
 "unicode"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/rbac"
 "github.com/jackc/pgx/v5"
)

var ErrInvalidToken=errors.New("invalid push token or platform")
func Register(ctx context.Context,a auth.Service,u auth.User,sessionID,token,platform string)error{
 if platform!="android"||len(token)<20||len(token)>4096||strings.IndexFunc(token,unicode.IsSpace)>=0{return ErrInvalidToken}
 lookup:=cryptox.Lookup(a.Config.LookupKey,"push_token",token)
 encrypted,e:=cryptox.Seal(a.Config.DataKey,token,"push_tokens:"+hex.EncodeToString(lookup)+":token");if e!=nil{return e}
 tx,e:=a.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background())
 // Match the auth service's user-before-session lock order.
 var role rbac.Role
 e=tx.QueryRow(ctx,`SELECT role FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL AND NOT must_change_password FOR UPDATE`,u.ID).Scan(&role)
 if errors.Is(e,pgx.ErrNoRows){return auth.ErrCredentials};if e!=nil{return e};if !rbac.Allows(role,"push.register"){return auth.ErrCredentials}
 var family string
 e=tx.QueryRow(ctx,`SELECT family_id::text FROM sessions WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL AND used_at IS NULL AND expires_at>now()`,sessionID,u.ID).Scan(&family)
 if errors.Is(e,pgx.ErrNoRows){return auth.ErrCredentials};if e!=nil{return e}
 if _,e=tx.Exec(ctx,`DELETE FROM push_tokens p WHERE p.user_id=$1 AND NOT EXISTS(SELECT 1 FROM sessions se WHERE se.user_id=p.user_id AND se.family_id=p.session_family_id AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now())`,u.ID);e!=nil{return e}
 _,e=tx.Exec(ctx,`INSERT INTO push_tokens(user_id,session_family_id,platform,token_encrypted,token_lookup) VALUES($1,$2,$3,$4,$5) ON CONFLICT(token_lookup) DO UPDATE SET user_id=EXCLUDED.user_id,session_family_id=EXCLUDED.session_family_id,platform=EXCLUDED.platform,token_encrypted=EXCLUDED.token_encrypted,updated_at=now()`,u.ID,family,platform,encrypted,lookup);if e!=nil{return e};return tx.Commit(ctx)
}
