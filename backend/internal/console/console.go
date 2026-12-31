package console

import (
 "context"
 "fmt"
 "os"
 "os/signal"
 "syscall"
 "time"

 "golang.org/x/term"
)

// Step reports elapsed time without leaking the returned error into logs.
func Step(label string, work func() error) error {
 start := time.Now()
 fmt.Println(label+"...")
 interactive := term.IsTerminal(int(os.Stdout.Fd()))
 interval := 5*time.Second
 if interactive { interval = 100*time.Millisecond }
 stop, done := make(chan struct{}), make(chan struct{})
 go func() {
  defer close(done)
  ticker := time.NewTicker(interval); defer ticker.Stop()
  frames := []string{"⠋","⠙","⠹","⠸","⠼","⠴","⠦","⠧","⠇","⠏"}
  i := 0
  for { select {
   case <-stop: return
   case <-ticker.C:
    if interactive { fmt.Printf("\r\x1b[2K%s %s %.1fs",frames[i%len(frames)],label,time.Since(start).Seconds()); i++ } else { fmt.Printf("  still working: %s (%.0fs)\n",label,time.Since(start).Seconds()) }
  } }
 }()
 err := work()
 close(stop); <-done
 if interactive { fmt.Print("\r\x1b[2K") }
 icon := "✅"; if err != nil { icon = "❌" }
 fmt.Printf("%s %s (%s)\n",icon,label,time.Since(start).Round(time.Millisecond))
 return err
}

func Main(run func(context.Context) error) {
 ctx, stop := signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
 err := run(ctx)
 cancelled := ctx.Err()!=nil
 stop()
 if cancelled { fmt.Fprintln(os.Stderr,"🛑 Cancelled"); os.Exit(130) }
 if err != nil { fmt.Fprintln(os.Stderr,"❌",err); os.Exit(1) }
}
