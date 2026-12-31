package commands

import (
 "context"
 "errors"
 "fmt"
 "time"
 "ledgify/backend/internal/config"
 "ledgify/backend/internal/console"
 "ledgify/backend/internal/seed"
 "ledgify/backend/internal/store"
)

func Seed() { console.Main(runSeed) }
func runSeed(ctx context.Context)error{
 start:=time.Now();fmt.Println("🌱 Ledgify database seeder")
 var c config.Config
 if err:=console.Step("⚙️  Loading configuration",func()error{var e error;c,e=config.LoadSeed();return e});err!=nil{return err}
 pool,err:=store.Connect(ctx,c.DatabaseURL);if err!=nil{return err};defer pool.Close()
 unlock,err:=store.SchemaLock(ctx,pool);if err!=nil{return errors.New("could not acquire schema lock")};defer unlock()
 if err=console.Step("🔍 Checking that migrations are up to date",func()error{return store.RequireCurrent(ctx,pool)});err!=nil{return err}
 if err=seed.Run(ctx,pool,c);err!=nil{return err}
 fmt.Printf("🎉 Seeding complete in %s\n👉 Next: go run ./backend/cmd/api\n",time.Since(start).Round(time.Millisecond));return nil
}
