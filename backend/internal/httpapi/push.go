package httpapi

import (
 "errors"
 "net/http"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/push"
 "github.com/go-chi/chi/v5"
)

func pushRoutes(r chi.Router,s auth.Service){
 r.With(Require("push.register")).Post("/push/tokens",func(w http.ResponseWriter,r *http.Request){
  var b struct{Token string `json:"token"`;Platform string `json:"platform"`};if !decode(w,r,&b){return}
  i:=r.Context().Value(identityKey{}).(identity)
  if e:=push.Register(r.Context(),s,i.User,i.Session,b.Token,b.Platform);e!=nil{if errors.Is(e,push.ErrInvalidToken){fail(w,400,"invalid_push_token","Invalid push token or platform");return};authError(w,e);return};w.WriteHeader(204)
 })
}
