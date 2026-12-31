package httpapi

import (
 "io"
 "encoding/json"
 "net/http"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/payout"
 "ledgify/backend/internal/xendit"
 "github.com/go-chi/chi/v5"
)
func payoutRoutes(r chi.Router,a auth.Service){
 s:=payout.Service{Auth:a};actor:=func(r *http.Request)identity{return r.Context().Value(identityKey{}).(identity)}
 r.With(Require("payouts.read")).Get("/payouts/summary",func(w http.ResponseWriter,r *http.Request){v,e:=s.Summary(r.Context(),actor(r).User);ledgerResult(w,200,v,e)})
 r.With(Require("payouts.read")).Get("/payouts",func(w http.ResponseWriter,r *http.Request){p,e:=pageFrom(r);if e!=nil{ledgerResult(w,200,nil,e);return};v,e:=s.List(r.Context(),actor(r).User,p);ledgerResult(w,200,v,e)})
 r.With(Require("payouts.read")).Post("/payouts/{id}/reconcile",func(w http.ResponseWriter,r *http.Request){i:=actor(r);if !limit(w,r,a,"payout-reconcile:user:"+i.User.ID){return};v,e:=s.ReconcilePayout(r.Context(),i.User,chi.URLParam(r,"id"));ledgerResult(w,200,v,e)})
 r.With(Require("payouts.read")).Get("/payout-institutions",func(w http.ResponseWriter,r *http.Request){v,e:=s.Institutions(r.Context(),actor(r).User);ledgerResult(w,200,v,e)})
 r.With(Require("payouts.read")).Get("/payout-accounts/{beneficiary}",func(w http.ResponseWriter,r *http.Request){v,e:=s.Accounts(r.Context(),actor(r).User,chi.URLParam(r,"beneficiary"));ledgerResult(w,200,v,e)})
 r.With(Require("payouts.write")).Put("/payout-accounts/{beneficiary}",func(w http.ResponseWriter,r *http.Request){
  var b struct{payout.AccountInput;ChallengeID string `json:"challengeId"`;Code string `json:"code"`};if !decode(w,r,&b){return};i:=actor(r);beneficiary:=chi.URLParam(r,"beneficiary")
  if beneficiary!="platform"&&beneficiary!="school"{ledgerResult(w,200,nil,ledger.Bad("Invalid beneficiary"));return}
  if b.ChallengeID==""{v,e:=s.PrepareAccount(r.Context(),i.User,i.Session,beneficiary,b.AccountInput);ledgerResult(w,200,v,e);return}
  action:="account_set";if beneficiary=="school"{action="account_submit"};v,e:=s.ConfirmAccount(r.Context(),i.User,i.Session,beneficiary,action,b.ChallengeID,b.Code);ledgerResult(w,200,v,e)
 })
 r.With(Require("payout_accounts.school.approve")).Post("/payout-accounts/{beneficiary}/approve",func(w http.ResponseWriter,r *http.Request){
  if chi.URLParam(r,"beneficiary")!="school"{ledgerResult(w,200,nil,ledger.Forbidden());return};var b struct{AccountID string `json:"accountId"`;Password string `json:"password"`;Channel string `json:"channel"`;ChallengeID string `json:"challengeId"`;Code string `json:"code"`};if !decode(w,r,&b){return};i:=actor(r)
  if b.ChallengeID==""{v,e:=s.PrepareApproval(r.Context(),i.User,i.Session,b.AccountID,b.Password,b.Channel);ledgerResult(w,200,v,e);return};v,e:=s.ConfirmAccount(r.Context(),i.User,i.Session,"school","account_approve",b.ChallengeID,b.Code);ledgerResult(w,200,v,e)
 })
 r.With(Require("payouts.write")).Post("/payouts/prepare",func(w http.ResponseWriter,r *http.Request){var b payout.PrepareInput;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.Prepare(r.Context(),i.User,i.Session,b);ledgerResult(w,200,v,e)})
 r.With(Require("payouts.write")).Post("/payouts/confirm",func(w http.ResponseWriter,r *http.Request){var b struct{ClientOpID string `json:"clientOpId"`;ChallengeID string `json:"challengeId"`;Code string `json:"code"`};if !decode(w,r,&b){return};i:=actor(r);v,e:=s.Confirm(r.Context(),i.User,i.Session,b.ClientOpID,b.ChallengeID,b.Code);ledgerResult(w,200,v,e)})
}
func publicPayoutRoutes(r chi.Router,a auth.Service){s:=payout.Service{Auth:a};r.Post("/webhooks/xendit/payouts",func(w http.ResponseWriter,r *http.Request){
 if !xendit.VerifyToken(r.Header.Get("x-callback-token"),a.Config.XenditWebhookToken){fail(w,401,"invalid_token","Invalid webhook token");return}
 raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,2<<20));if e!=nil{fail(w,400,"invalid_body","Invalid webhook body");return}
 var event struct{Type string `json:"event"`;Data struct{ID string `json:"id"`;Reference string `json:"reference_id"`} `json:"data"`};if json.Unmarshal(raw,&event)!=nil||event.Type==""{fail(w,400,"invalid_event","Invalid webhook event");return}
 switch event.Type{case "payout.succeeded","payout.failed","payout.reversed":default:w.WriteHeader(204);return};if !xendit.ValidPayout(event.Data.ID)||event.Data.Reference==""{fail(w,400,"invalid_event","Invalid webhook event");return}
 if e=s.Callback(r.Context(),event.Data.Reference,event.Data.ID);e!=nil{ledgerResult(w,200,nil,e);return};w.WriteHeader(204)
})}
