package ledger

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "regexp"
 "strings"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/rbac"
 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgconn"
 "github.com/jackc/pgx/v5/pgxpool"
)

// Service owns the ledger's transaction and authorization boundaries.
type Service struct { Auth auth.Service }
type Error struct { Status int; Code, Message string }
func (e *Error) Error() string { return e.Message }
func Bad(message string) error { return &Error{400,"invalid_input",message} }
func Conflict(message string) error { return &Error{409,"conflict",message} }
func NotFound() error { return &Error{404,"not_found","Record not found"} }
func Forbidden() error { return &Error{403,"forbidden","Permission denied"} }
func Translate(err error) error {
 if errors.Is(err,pgx.ErrNoRows){return NotFound()}
 var e *pgconn.PgError
 if errors.As(err,&e){switch e.Code{case "23505":return Conflict("A record with this identifier already exists");case "23514":if e.ConstraintName=="last_active_admin"{return Conflict("The last active administrator cannot be deactivated or demoted")};return Bad("Record violates a ledger constraint");case "22P02","22003","23503":return Bad("Invalid record value or reference")}}
 return err
}
var uuidPattern=regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
func ValidID(id string) bool{return uuidPattern.MatchString(id)}
func requireID(id string)error{if !ValidID(id){return Bad("Invalid UUID")};return nil}
func Permit(u auth.User,permission string)error{if u.MustChangePassword||u.Status!="active"||!rbac.Allows(u.Role,permission){return Forbidden()};return nil}
// Serialize ledger changes within an institution. Recheck the actor after taking
// the lock, so a concurrently deactivated or demoted account cannot mutate data.
func (s Service) write(ctx context.Context,u auth.User,session,permission string,fn func(pgx.Tx)error)error{
 if err:=Permit(u,permission);err!=nil{return err}
 tx,err:=BeginTransaction(ctx,s.Auth.DB);if err!=nil{return err};defer tx.Rollback(context.Background())
 if _,err=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR NO KEY UPDATE`,u.InstitutionID);err!=nil{return err}
 var role rbac.Role;var active bool
 err=tx.QueryRow(ctx,`SELECT role,status='active' AND deleted_at IS NULL AND NOT must_change_password AND EXISTS(SELECT 1 FROM sessions WHERE id=$3 AND user_id=users.id AND revoked_at IS NULL AND used_at IS NULL AND expires_at>now()) FROM users WHERE id=$1 AND institution_id=$2 FOR UPDATE`,u.ID,u.InstitutionID,session).Scan(&role,&active)
 if errors.Is(err,pgx.ErrNoRows){return Forbidden()};if err!=nil{return err};if !active||role!=u.Role||!rbac.Allows(role,permission){return Forbidden()}
 if err=fn(tx);err!=nil{return Translate(err)};return Translate(tx.Commit(ctx))
}
// A sync operation owns the outer transaction; regular writes use a savepoint
// inside it. Committing the savepoint does not commit the operation.
type transactionKey struct{}
func BeginTransaction(ctx context.Context, db *pgxpool.Pool)(pgx.Tx,error){
 if tx,ok:=ctx.Value(transactionKey{}).(pgx.Tx);ok{return tx.Begin(ctx)}
 return db.Begin(ctx)
}
func(s Service) Operation(ctx context.Context,u auth.User,session string,fn func(context.Context,pgx.Tx)error)error{
 return s.write(ctx,u,session,"sync.push",func(tx pgx.Tx)error{return fn(context.WithValue(ctx,transactionKey{},tx),tx)})
}
func Audit(ctx context.Context,tx pgx.Tx,u auth.User,action,id string)error{
 _,err:=tx.Exec(ctx,`INSERT INTO audit_logs(institution_id,actor_id,action,entity_id) VALUES($1,$2,$3,$4)`,u.InstitutionID,u.ID,action,id);return err
}
// All change-log writers must acquire this same transaction-scoped advisory lock
// before allocating a cursor. Payloads must never contain passwords or secrets.
func AppendChange(ctx context.Context,tx pgx.Tx,institution,entity,id,payer string,version int64,value any)error{
 if _,err:=tx.Exec(ctx,`SELECT id FROM institutions WHERE id=$1 FOR KEY SHARE`,institution);err!=nil{return err}
 if payer!=""{if _,err:=tx.Exec(ctx,`SELECT id FROM users WHERE id=$1 FOR KEY SHARE`,payer);err!=nil{return err}}
 if _,err:=tx.Exec(ctx,`SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`,institution);err!=nil{return err}
 payload,err:=json.Marshal(value);if err!=nil{return err}
 _,err=tx.Exec(ctx,`INSERT INTO change_log(institution_id,entity,entity_id,payer_id,version,action,payload) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,'upsert',$6::jsonb)`,institution,entity,id,payer,version,string(payload));return err
}
func validText(s string,max int)bool{return strings.TrimSpace(s)!=""&&len(s)<=max&&!strings.ContainsRune(s,0)}
func validProgram(s string)bool{switch s{case "All Levels","Nursery","Kinder 1","Kinder 2","Grade 1","Grade 2","Grade 3","Grade 4","Grade 5","Grade 6":return true};return false}
const MaxCentavos int64=100_000_000_000
func ValidAmount(n int64)bool{return n>0&&n<=MaxCentavos}
type Period struct { Year int `json:"periodYear"`; Month int `json:"periodMonth"` }
func (p Period) Validate()error{if p.Year<1900||p.Year>9999||p.Month<1||p.Month>12{return Bad("Invalid payment period")};return nil}
func ManilaPeriod()Period{n:=time.Now().In(time.FixedZone("Asia/Manila",8*3600));return Period{n.Year(),int(n.Month())}}
type Page struct{ Limit,Offset int }
func (p Page) Validate()error{if p.Limit<1||p.Limit>500||p.Offset<0||p.Offset>1000000{return Bad("Invalid pagination")};return nil}
func expectVersion(want,actual int64)error{if want<1{return Bad("version is required")};if want!=actual{return &Error{409,"version_conflict",fmt.Sprintf("Record changed; current version is %d",actual)}};return nil}
