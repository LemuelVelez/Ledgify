package httpapi

import (
 "io"
 "net/http"
 "net/url"
 "encoding/json"
 "errors"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/xendit"
 "github.com/go-chi/chi/v5"
)
func checkoutRoutes(r chi.Router,a auth.Service){
 s:=ledger.Service{Auth:a}
 r.With(Require("checkout.create")).Post("/checkouts",func(w http.ResponseWriter,r *http.Request){
  var b ledger.CheckoutInput;if !decode(w,r,&b){return};i:=r.Context().Value(identityKey{}).(identity)
  c,e:=s.CreateCheckout(r.Context(),i.User,i.Session,b);ledgerResult(w,201,c,e)
 })
 r.With(Require("checkout.create")).Get("/checkouts/{id}",func(w http.ResponseWriter,r *http.Request){
  i:=r.Context().Value(identityKey{}).(identity);c,e:=s.Checkout(r.Context(),i.User,chi.URLParam(r,"id"));ledgerResult(w,200,c,e)
 })
}
func publicCheckoutRoutes(r chi.Router,a auth.Service){
 s:=ledger.Service{Auth:a}
 r.Get("/pay/return",func(w http.ResponseWriter,r *http.Request){
  id:=r.URL.Query().Get("checkoutId");if !ledger.ValidID(id){fail(w,400,"invalid_checkout","Invalid checkout ID");return}
  // Browser navigation is never a payment confirmation.
  result:="returned";if r.URL.Query().Get("result")=="cancel"{result="cancelled"}
  if r.URL.Query().Get("mode")=="browser"{
   w.Header().Set("Content-Type","text/html; charset=utf-8")
   // No script, user data or payment assertion is present in the return page.
   _,_=io.WriteString(w,`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Ledgify checkout return</title></head><body><main><h1>Return to Ledgify</h1><p>You have returned from the payment provider. This page does not confirm a payment.</p><p>Close this tab and return to your original Ledgify tab. Refresh the checkout status there.</p></main></body></html>`);return
  }
  q:=url.Values{"checkoutId":{id},"result":{result}}
  http.Redirect(w,r,a.Config.AppDeepLink+"checkout-result?"+q.Encode(),http.StatusSeeOther)
 })
 r.Post("/webhooks/xendit/sessions",func(w http.ResponseWriter,r *http.Request){
  if !xendit.VerifyToken(r.Header.Get("x-callback-token"),a.Config.XenditWebhookToken){fail(w,401,"invalid_token","Invalid webhook token");return}
  raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,2<<20));if e!=nil{fail(w,400,"invalid_body","Invalid webhook body");return}
  var event struct{Type string `json:"event"`; Data struct{ID string `json:"payment_session_id"`; Reference string `json:"reference_id"`} `json:"data"`};if json.Unmarshal(raw,&event)!=nil||event.Type==""{fail(w,400,"invalid_event","Invalid webhook event");return}
  if event.Type!="payment_session.completed"&&event.Type!="payment_session.expired"{w.WriteHeader(204);return}
  if !xendit.ValidSession(event.Data.ID)||event.Data.Reference==""{fail(w,400,"invalid_event","Invalid webhook event");return}
  remote,e:=s.GatherCheckout(r.Context(),event.Data.ID,event.Data.Reference);if e==nil{_,e=s.SettleCheckout(r.Context(),remote,event.Type)};if e!=nil{var le *ledger.Error;if errors.As(e,&le)&&le.Status==404{w.WriteHeader(204);return};ledgerResult(w,200,nil,e);return};w.WriteHeader(204)
 })
}
