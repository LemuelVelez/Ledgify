package httpapi

import (
 "errors"
 "io"
 "net/http"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/jobs"
 "ledgify/backend/internal/sms"
 "github.com/go-chi/chi/v5"
)
func smsRoutes(r chi.Router,a auth.Service){
 s:=jobs.Service{Auth:a}
 r.With(Require("sms.read")).Get("/sms",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};i:=r.Context().Value(identityKey{}).(identity);v,e:=sms.Logs(r.Context(),a,i.User,p.Limit,p.Offset);if errors.Is(e,sms.ErrForbidden){fail(w,403,"forbidden","Permission denied");return};ledgerResult(w,200,v,e)})
 r.With(Require("sms.send")).Post("/sms/reminders",func(w http.ResponseWriter,r *http.Request){var b jobs.ReminderInput;if !decode(w,r,&b){return};i:=r.Context().Value(identityKey{}).(identity);v,e:=s.ManualReminder(r.Context(),i.User,i.Session,b);ledgerResult(w,202,v,e)})
}
func publicSMSRoutes(r chi.Router,a auth.Service){
 r.Post("/webhooks/mysms",func(w http.ResponseWriter,r *http.Request){
  raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,1<<20));if e!=nil{fail(w,400,"invalid_body","Invalid webhook body");return}
  if !sms.Verify(r.Header.Get("X-Textbee-Signature"),raw,a.Config.MySMSWebhookSecret,time.Now()){fail(w,401,"invalid_signature","Invalid webhook signature");return}
  event,e:=sms.Parse(raw);if e!=nil{fail(w,400,"invalid_event","Invalid SMS event");return}
  e=sms.ApplyEvent(r.Context(),a,event);switch{case e==nil:w.WriteHeader(204);case errors.Is(e,sms.ErrUnknownBatch):fail(w,503,"batch_not_ready","SMS batch not yet recorded");case errors.Is(e,sms.ErrInvalidEvent):fail(w,400,"invalid_event","Invalid SMS event");default:fail(w,500,"internal","Webhook could not be processed")}
 })
}
