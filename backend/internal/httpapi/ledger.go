package httpapi

import (
 "errors"
 "net/http"
 "strconv"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/ledger"
 "github.com/go-chi/chi/v5"
)

func ledgerResult(w http.ResponseWriter,status int,v any,err error){
 if err==nil{respond(w,status,v);return};var e *ledger.Error;if errors.As(ledger.Translate(err),&e){fail(w,e.Status,e.Code,e.Message);return};fail(w,500,"internal","Request could not be completed")
}
func pageFrom(r *http.Request)(ledger.Page,error){
 p:=ledger.Page{Limit:100};q:=r.URL.Query();var e error
 if v:=q.Get("limit");v!=""{p.Limit,e=strconv.Atoi(v);if e!=nil{return p,ledger.Bad("Invalid limit")}}
 if v:=q.Get("offset");v!=""{p.Offset,e=strconv.Atoi(v);if e!=nil{return p,ledger.Bad("Invalid offset")}}
 return p,p.Validate()
}
func periodFrom(r *http.Request)(ledger.Period,error){
 p:=ledger.ManilaPeriod();q:=r.URL.Query();year,month:=q.Get("periodYear"),q.Get("periodMonth");if year==""&&month==""{return p,nil};var e error
 p.Year,e=strconv.Atoi(year);if e!=nil{return p,ledger.Bad("Invalid period year")};p.Month,e=strconv.Atoi(month);if e!=nil{return p,ledger.Bad("Invalid period month")};return p,p.Validate()
}
func ledgerRoutes(r chi.Router,a auth.Service){
 s:=ledger.Service{Auth:a}
 actor:=func(r *http.Request)identity{return r.Context().Value(identityKey{}).(identity)}
 r.With(Require("fees.read")).Get("/fees",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.Fees(r.Context(),actor(r).User,p);ledgerResult(w,200,v,e)})
 r.With(Require("fees.read")).Get("/fees/{id}",func(w http.ResponseWriter,r *http.Request){v,e:=s.Fee(r.Context(),actor(r).User,chi.URLParam(r,"id"));ledgerResult(w,200,v,e)})
 r.With(Require("fees.write")).Post("/fees",func(w http.ResponseWriter,r *http.Request){var b ledger.FeeInput;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.CreateFee(r.Context(),i.User,i.Session,b);ledgerResult(w,201,v,e)})
 r.With(Require("fees.write")).Put("/fees/{id}",func(w http.ResponseWriter,r *http.Request){var b ledger.FeeInput;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.UpdateFee(r.Context(),i.User,i.Session,chi.URLParam(r,"id"),b);ledgerResult(w,200,v,e)})
 r.With(Require("fees.write")).Post("/fees/{id}/deactivate",func(w http.ResponseWriter,r *http.Request){var b struct{Version int64 `json:"version"`};if !decode(w,r,&b){return};i:=actor(r);v,e:=s.DeactivateFee(r.Context(),i.User,i.Session,chi.URLParam(r,"id"),b.Version);ledgerResult(w,200,v,e)})
 r.With(Require("members.read")).Get("/members",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.Members(r.Context(),actor(r).User,p);ledgerResult(w,200,v,e)})
 r.With(Require("members.read")).Get("/members/{id}",func(w http.ResponseWriter,r *http.Request){v,e:=s.Member(r.Context(),actor(r).User,chi.URLParam(r,"id"));ledgerResult(w,200,v,e)})
 r.With(Require("members.write")).Post("/members",func(w http.ResponseWriter,r *http.Request){var b ledger.MemberInput;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.CreateMember(r.Context(),i.User,i.Session,b);ledgerResult(w,201,v,e)})
 r.With(Require("members.write")).Put("/members/{id}",func(w http.ResponseWriter,r *http.Request){var b ledger.MemberInput;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.UpdateMember(r.Context(),i.User,i.Session,chi.URLParam(r,"id"),b);ledgerResult(w,200,v,e)})
 r.With(Require("members.write")).Post("/members/{id}/deactivate",func(w http.ResponseWriter,r *http.Request){var b struct{Version int64 `json:"version"`};if !decode(w,r,&b){return};i:=actor(r);v,e:=s.DeactivateMember(r.Context(),i.User,i.Session,chi.URLParam(r,"id"),b.Version);ledgerResult(w,200,v,e)})
 r.With(Require("payments.read")).Get("/payments",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.Payments(r.Context(),actor(r).User,p);ledgerResult(w,200,v,e)})
 r.With(Require("payments.read")).Get("/payments/{id}",func(w http.ResponseWriter,r *http.Request){v,e:=s.Payment(r.Context(),actor(r).User,chi.URLParam(r,"id"));ledgerResult(w,200,v,e)})
 r.With(Require("payments.cash")).Post("/payments",func(w http.ResponseWriter,r *http.Request){var b ledger.CashInput;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.RecordCash(r.Context(),i.User,i.Session,b);ledgerResult(w,201,v,e)})
 r.With(Require("payments.void")).Post("/payments/{id}/void",func(w http.ResponseWriter,r *http.Request){var b struct{Reason string `json:"reason"`};if !decode(w,r,&b){return};i:=actor(r);v,e:=s.VoidPayment(r.Context(),i.User,i.Session,chi.URLParam(r,"id"),b.Reason);ledgerResult(w,200,v,e)})
 r.With(Require("balances.read")).Get("/balances",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};period,e:=periodFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.Balances(r.Context(),actor(r).User,period,p);ledgerResult(w,200,v,e)})
 r.With(Require("dashboard.read")).Get("/dashboard",func(w http.ResponseWriter,r *http.Request){period,e:=periodFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.Dashboard(r.Context(),actor(r).User,period);ledgerResult(w,200,v,e)})
 r.With(Require("audit.read")).Get("/audit-logs",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.AuditEntries(r.Context(),actor(r).User,p);ledgerResult(w,200,v,e)})
}
