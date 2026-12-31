package httpapi

import (
 "encoding/json"
 "io"
 "net/http"
 "strconv"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/ledger"
 ledgersync "ledgify/backend/internal/sync"
 "github.com/go-chi/chi/v5"
)

func syncRoutes(r chi.Router,a auth.Service){
 s:=ledgersync.Service{Auth:a}
 r.With(Require("sync.push")).Post("/sync/push",func(w http.ResponseWriter,r *http.Request){
  var body struct{Operations []ledgersync.Operation `json:"operations"`}
  d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1<<20));d.DisallowUnknownFields()
  if d.Decode(&body)!=nil||d.Decode(new(any))!=io.EOF{fail(w,400,"invalid_body","Invalid sync request body");return}
  actor:=r.Context().Value(identityKey{}).(identity)
  result,e:=s.Push(r.Context(),actor.User,actor.Session,body.Operations)
  ledgerResult(w,200,result,e)
 })
 r.With(Require("sync.pull")).Get("/sync/pull",func(w http.ResponseWriter,r *http.Request){
  q:=r.URL.Query();var cursor int64;var e error
  if raw:=q.Get("cursor");raw!=""{cursor,e=strconv.ParseInt(raw,10,64);if e!=nil{ledgerResult(w,200,nil,ledger.Bad("Invalid sync cursor"));return}}
  limit:=ledgersync.MaxPage
  if raw:=q.Get("limit");raw!=""{limit,e=strconv.Atoi(raw);if e!=nil{ledgerResult(w,200,nil,ledger.Bad("Invalid sync limit"));return}}
  actor:=r.Context().Value(identityKey{}).(identity)
  result,e:=s.Pull(r.Context(),actor.User,actor.Session,cursor,limit)
  ledgerResult(w,200,result,e)
 })
}
