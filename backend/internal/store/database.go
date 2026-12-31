package store

import (
 "context"
 "database/sql"
 "errors"
 "fmt"
 "strings"
 "time"

 "ledgify/backend/internal/console"
 "ledgify/backend/migrations"
 "github.com/jackc/pgx/v5/pgconn"
 "github.com/jackc/pgx/v5/pgxpool"
 "github.com/jackc/pgx/v5/stdlib"
 "github.com/pressly/goose/v3"
)

const schemaLock int64 = 883201

func Connect(ctx context.Context, dsn string) (*pgxpool.Pool,error) {
 cfg,err := pgxpool.ParseConfig(dsn)
 if err != nil { return nil,errors.New("invalid DATABASE_URL; check URL syntax and sslmode") }
 cfg.ConnConfig.ConnectTimeout=5*time.Second
 cfg.ConnConfig.RuntimeParams["timezone"]="UTC"
 if cfg.MaxConns<2 { cfg.MaxConns=2 }
 for attempt:=1;attempt<=10;attempt++ {
  var pool *pgxpool.Pool
  err=console.Step(fmt.Sprintf("🔌 Connecting to PostgreSQL at %s:%d/%s (attempt %d/10)",cfg.ConnConfig.Host,cfg.ConnConfig.Port,cfg.ConnConfig.Database,attempt),func() error {
   attemptCtx,cancel:=context.WithTimeout(ctx,5*time.Second);defer cancel()
   var e error
   pool,e=pgxpool.NewWithConfig(attemptCtx,cfg.Copy());if e!=nil{return e}
   return pool.Ping(attemptCtx)
  })
  if err==nil{return pool,nil}
  if pool!=nil{pool.Close()}
  if ctx.Err()!=nil{return nil,ctx.Err()}
  if attempt<10 { fmt.Println("⚠️  Connection failed, retrying in 1s");select{case <-ctx.Done():return nil,ctx.Err();case <-time.After(time.Second):} }
 }
 return nil,connectionError(err)
}

func connectionError(err error) error {
 var pg *pgconn.PgError
 if errors.As(err,&pg) { switch pg.Code {
  case "28P01","28000":return errors.New("PostgreSQL authentication failed; check the username and password in DATABASE_URL")
  case "3D000":return errors.New("database does not exist; create the database named in DATABASE_URL")
 } }
 message:=strings.ToLower(err.Error())
 switch {
 case strings.Contains(message,"tls"),strings.Contains(message,"ssl"),strings.Contains(message,"certificate"):return errors.New("PostgreSQL SSL connection failed; check sslmode and trusted CA certificates")
 case strings.Contains(message,"refused"),strings.Contains(message,"timeout"),errors.Is(err,context.DeadlineExceeded):return errors.New("PostgreSQL did not respond; start the server and check host, port and firewall")
 default:return errors.New("PostgreSQL connection failed; check DATABASE_URL and server availability")
 }
}

// Hold a dedicated session lock over the entire schema operation, including
// status and each individually applied migration. All three commands use it.
func SchemaLock(ctx context.Context,pool *pgxpool.Pool)(func(),error){
 conn,err:=pool.Acquire(ctx);if err!=nil{return nil,err}
 err=console.Step("🔒 Waiting for the migration lock",func()error{_,e:=conn.Exec(ctx,"SELECT pg_advisory_lock($1)",schemaLock);return e})
 if err!=nil{raw:=conn.Hijack();_ = raw.Close(context.Background());return nil,err}
 return func(){
  // Closing the physical session always releases its advisory lock, including
  // on cancellation or a broken connection.
  raw:=conn.Hijack();_ = raw.Close(context.Background())
 },nil
}

func Provider(pool *pgxpool.Pool)(*goose.Provider,*sql.DB,error){
 cfg:=pool.Config().ConnConfig.Copy()
 db:=stdlib.OpenDB(*cfg)
 db.SetMaxOpenConns(2)
 p,err:=goose.NewProvider(goose.DialectPostgres,db,migrations.FS,goose.WithDisableGlobalRegistry(true),goose.WithLogger(goose.NopLogger()))
 if err!=nil{db.Close();return nil,nil,err};return p,db,nil
}

func RequireCurrent(ctx context.Context,pool *pgxpool.Pool) error {
 p,db,err:=Provider(pool);if err!=nil{return err};defer db.Close()
 status,err:=p.Status(ctx);if err!=nil{return errors.New("could not read migration status; run \"go run ./migrate\" first")}
 for _,m:=range status{if m.State!=goose.StateApplied{return errors.New("Run \"go run ./migrate\" first")}}
 return nil
}

// Only static schema migrations use this error formatter; do not use it for
// statements containing user data or credentials.
func MigrationError(err error) error {
 var pg *pgconn.PgError
 if errors.As(err,&pg){return fmt.Errorf("PostgreSQL %s: %s",pg.Code,pg.Message)}
 if errors.Is(err,context.Canceled){return err}
 return errors.New("migration operation failed")
}
