package httpapi

import (
 "net/http"
 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/otp"
 "github.com/go-chi/chi/v5"
)
func otpRoutes(r chi.Router,a auth.Service){
 s:=otp.Service{Auth:a}
 r.With(Require("payouts.write")).Get("/otp/channels",func(w http.ResponseWriter,r *http.Request){i:=r.Context().Value(identityKey{}).(identity);v,e:=s.Channels(r.Context(),i.User,i.Session);ledgerResult(w,200,v,e)})
 r.With(Require("payouts.write")).Post("/otp/{challengeId}/resend",func(w http.ResponseWriter,r *http.Request){
  var b struct{Channel string `json:"channel"`};if !decode(w,r,&b){return};i:=r.Context().Value(identityKey{}).(identity)
  v,e:=s.Resend(r.Context(),i.User,i.Session,chi.URLParam(r,"challengeId"),b.Channel);ledgerResult(w,200,v,e)
 })
}
