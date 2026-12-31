package mail

import (
 "context"
 "crypto/tls"
 "errors"
 "fmt"
 "mime"
 "net"
 stdmail "net/mail"
 "net/smtp"
 "strconv"
 "strings"
 "time"

 "ledgify/backend/internal/config"
)

// Never submit authentication or message data until TLS is established.
// Errors intentionally omit SMTP responses, which can contain destinations.
func Send(ctx context.Context,c config.Config,to,subject,body string)error{
 failure:=errors.New("SMTP delivery failed")
 from,e:=stdmail.ParseAddress(c.SMTPFrom);if e!=nil{return failure}
 dest,e:=stdmail.ParseAddress(to);if e!=nil||dest.Address!=to||strings.ContainsAny(to+subject,"\r\n"){return failure}
 ctx,cancel:=context.WithTimeout(ctx,20*time.Second);defer cancel()
 address:=net.JoinHostPort(c.SMTPHost,strconv.Itoa(c.SMTPPort));tlsConfig:=&tls.Config{ServerName:c.SMTPHost,MinVersion:tls.VersionTLS12}
 var conn net.Conn
 dialer:=&net.Dialer{Timeout:8*time.Second}
 if c.SMTPPort==465{conn,e=(&tls.Dialer{NetDialer:dialer,Config:tlsConfig}).DialContext(ctx,"tcp",address)}else{conn,e=dialer.DialContext(ctx,"tcp",address)}
 if e!=nil{return failure};defer conn.Close();deadline,_:=ctx.Deadline();if conn.SetDeadline(deadline)!=nil{return failure}
 stop:=context.AfterFunc(ctx,func(){_ = conn.Close()});defer stop()
 smtpClient,e:=smtp.NewClient(conn,c.SMTPHost);if e!=nil{return failure};defer smtpClient.Close()
 if c.SMTPPort!=465{if ok,_:=smtpClient.Extension("STARTTLS");!ok{return errors.New("SMTP TLS unavailable")};if smtpClient.StartTLS(tlsConfig)!=nil{return failure}}
 if _,ok:=smtpClient.TLSConnectionState();!ok{return failure}
 if smtpClient.Auth(smtp.PlainAuth("",c.SMTPUsername,c.SMTPPassword,c.SMTPHost))!=nil{return failure}
 if smtpClient.Mail(from.Address)!=nil||smtpClient.Rcpt(dest.Address)!=nil{return failure}
 w,e:=smtpClient.Data();if e!=nil{return failure}
 text:=strings.ReplaceAll(strings.ReplaceAll(body,"\r\n","\n"),"\n","\r\n")
 _,e=fmt.Fprintf(w,"From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n",from.String(),dest.String(),mime.QEncoding.Encode("UTF-8",subject),time.Now().UTC().Format(time.RFC1123Z),text)
 if e!=nil{return failure};if w.Close()!=nil{return failure};_ = smtpClient.Quit();return nil
}
