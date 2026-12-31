package commands

import (
 "bufio"
 "context"
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "time"

 "ledgify/backend/internal/config"
 "ledgify/backend/internal/console"
 "ledgify/backend/internal/store"
 "github.com/pressly/goose/v3"
)

func Migrate() { console.Main(runMigrate) }
func runMigrate(ctx context.Context)error{
 action:="up"
 if len(os.Args)>2{return errors.New("usage: go run migrate [status|down]")}
 if len(os.Args)==2{action=os.Args[1]}
 if action!="up"&&action!="status"&&action!="down"{return errors.New("usage: go run migrate [status|down]")}
 start:=time.Now();fmt.Println("🚀 Ledgify database migration")
 var c config.Config
 if err:=console.Step("⚙️  Loading configuration",func()error{var e error;c,e=config.LoadDatabase();return e});err!=nil{return err}
 pool,err:=store.Connect(ctx,c.DatabaseURL);if err!=nil{return err};defer pool.Close()
 unlock,err:=store.SchemaLock(ctx,pool);if err!=nil{return errors.New("could not acquire schema lock")};defer unlock()
 p,db,err:=store.Provider(pool);if err!=nil{return errors.New("could not initialize migration provider")};defer db.Close()
 var statuses []*goose.MigrationStatus
 if err=console.Step("🔍 Checking migrations",func()error{var e error;statuses,e=p.Status(ctx);return e});err!=nil{return store.MigrationError(err)}
 var pending []*goose.MigrationStatus;var latest *goose.MigrationStatus; applied:=0
 for _,s:=range statuses{if s.State==goose.StateApplied{applied++;if latest==nil||s.Source.Version>latest.Source.Version{latest=s}}else{pending=append(pending,s)}}
 fmt.Printf("📋 %d found, %d applied, %d pending\n",len(statuses),applied,len(pending))
 if action=="status"{for _,s:=range statuses{fmt.Printf("%s  %s\n",s.State,filepath.Base(s.Source.Path))};return nil}
 if action=="down"{
  if latest==nil{fmt.Println("✨ No applied migration to roll back");return nil}
  name:=filepath.Base(latest.Source.Path)
  fmt.Printf("⚠️ Roll back %s? This may delete data. [y/N] ",name)
  answer:=make(chan string,1);go func(){line,_:=bufio.NewReader(os.Stdin).ReadString('\n');answer<-strings.TrimSpace(line)}()
  select{case <-ctx.Done():return ctx.Err();case line:=<-answer:if !strings.EqualFold(line,"y"){fmt.Println("Rollback cancelled");return nil}}
  if err=console.Step("↩️ Rolling back "+name,func()error{_,e:=p.Down(ctx);return e});err!=nil{return fmt.Errorf("%s: %w; earlier migrations remain applied",name,store.MigrationError(err))};return nil
 }
 if len(pending)==0{fmt.Println("✨ Database is already up to date");return nil}
 for i,s:=range pending{
  name:=filepath.Base(s.Source.Path)
  if err=console.Step(fmt.Sprintf("[%d/%d] Applying %s",i+1,len(pending),name),func()error{_,e:=p.UpByOne(ctx);return e});err!=nil{return fmt.Errorf("%s: %w; earlier migrations remain applied",name,store.MigrationError(err))}
 }
 fmt.Printf("🎉 Migration complete: %d applied in %s\n👉 Next: go run seed\n",len(pending),time.Since(start).Round(time.Millisecond));return nil
}
