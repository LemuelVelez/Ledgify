package main

import (
 "context"
 "errors"
 "log/slog"
 "net/http"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/config"
 "ledgify/backend/internal/console"
 "ledgify/backend/internal/httpapi"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/jobs"
 "ledgify/backend/internal/payout"
 "ledgify/backend/internal/store"
)

func main(){console.Main(run)}
func run(ctx context.Context)error{
 var c config.Config
 if err:=console.Step("⚙️  Loading configuration",func()error{var e error;c,e=config.Load();return e});err!=nil{return err}
 pool,err:=store.Connect(ctx,c.DatabaseURL);if err!=nil{return err};defer pool.Close()
 unlock,err:=store.SchemaLock(ctx,pool);if err!=nil{return errors.New("could not acquire schema lock")}
 err=console.Step("🔍 Checking that migrations are up to date",func()error{return store.RequireCurrent(ctx,pool)})
 unlock();if err!=nil{return err}
 var adminExists bool
 if err=pool.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM users WHERE role='admin' AND status='active' AND deleted_at IS NULL)").Scan(&adminExists);err!=nil{return errors.New("could not check administrator setup")}
 if !adminExists{return errors.New("Run \"go run ./seeder\" first")}
 workerCtx,cancelWorker:=context.WithCancel(ctx);defer cancelWorker()
 go func(){ticker:=time.NewTicker(5*time.Minute);defer ticker.Stop();for{select{case <-workerCtx.Done():return;case <-ticker.C:
  if _,e:=pool.Exec(workerCtx,"DELETE FROM auth_rate_limits WHERE expires_at<now()-interval '1 hour'");e!=nil&&workerCtx.Err()==nil{slog.Warn("auth rate limit cleanup failed")}
 }}}()
 s:=auth.Service{DB:pool,Config:c}
 checkoutService:=ledger.Service{Auth:s}
 go checkoutService.RunCheckoutWorker(workerCtx)
 notificationService:=jobs.Service{Auth:s}
 go notificationService.Run(workerCtx)
 payoutService:=payout.Service{Auth:s}
 if c.WalletAccountNumber==""{slog.Warn("payouts disabled: PAYMONGO_WALLET_ACCOUNT_NUMBER is not configured")}else{go payoutService.Run(workerCtx)}
 server:=&http.Server{Addr:":"+c.Port,Handler:httpapi.Router(s),ReadHeaderTimeout:5*time.Second,ReadTimeout:15*time.Second,WriteTimeout:30*time.Second,IdleTimeout:60*time.Second,MaxHeaderBytes:16384}
 done:=make(chan error,1);slog.Info("API listening","port",c.Port)
 go func(){done<-server.ListenAndServe()}()
 select{case err=<-done:if errors.Is(err,http.ErrServerClosed){return nil};return errors.New("HTTP server failed")
 case <-ctx.Done():shutdown,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel();return server.Shutdown(shutdown)}
}
