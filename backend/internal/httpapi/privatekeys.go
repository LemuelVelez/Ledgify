package httpapi

import (
 "encoding/json"
 "io"
 "net/http"

 "github.com/go-chi/chi/v5"
 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/privatekeys"
)

func privateKeyRoutes(r chi.Router,a auth.Service){
 s:=privatekeys.Service{Auth:a}
 actor:=func(r *http.Request)identity{return r.Context().Value(identityKey{}).(identity)}
 r.With(Require("keys.self")).Get("/keys/me",func(w http.ResponseWriter,r *http.Request){i:=actor(r);v,e:=s.Backup(r.Context(),i.User,i.Session);ledgerResult(w,200,v,e)})
 r.With(Require("keys.self")).Put("/keys/me",func(w http.ResponseWriter,r *http.Request){var b privatekeys.Backup;if !decode(w,r,&b){return};i:=actor(r);v,e:=s.SaveBackup(r.Context(),i.User,i.Session,b);ledgerResult(w,200,v,e)})
 r.With(Require("keys.records")).Get("/keys/recipients",func(w http.ResponseWriter,r *http.Request){i:=actor(r);q:=r.URL.Query();v,e:=s.Recipients(r.Context(),i.User,i.Session,q.Get("type"),q.Get("id"));ledgerResult(w,200,v,e)})
 r.With(Require("keys.rotate")).Get("/encrypted-records/rotation",func(w http.ResponseWriter,r *http.Request){i:=actor(r);v,e:=s.Pending(r.Context(),i.User,i.Session,r.URL.Query().Get("after"));ledgerResult(w,200,v,e)})
 r.With(Require("keys.records")).Get("/encrypted-records/{type}/{id}",func(w http.ResponseWriter,r *http.Request){i:=actor(r);v,e:=s.Record(r.Context(),i.User,i.Session,chi.URLParam(r,"type"),chi.URLParam(r,"id"));ledgerResult(w,200,v,e)})
 r.With(Require("keys.records")).Put("/encrypted-records/{type}/{id}",func(w http.ResponseWriter,r *http.Request){
  var b privatekeys.Input;d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,256<<10));d.DisallowUnknownFields();if d.Decode(&b)!=nil||d.Decode(new(any))!=io.EOF{fail(w,400,"invalid_body","Invalid encrypted record");return}
  i:=actor(r);v,e:=s.SaveRecord(r.Context(),i.User,i.Session,chi.URLParam(r,"type"),chi.URLParam(r,"id"),b);ledgerResult(w,200,v,e)
 })
}
