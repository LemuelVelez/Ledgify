package push

import (
 "context"
 "time"

 "ledgify/backend/internal/config"
 "ledgify/backend/internal/cryptox"
 "github.com/jackc/pgx/v5"
)

type Message struct{
 UserID,Kind,Title,Body,Route,EntityID string
 Priority int
 RunAt time.Time
 ExpiresAt *time.Time
}

// Each device has its own durable delivery job; raw tokens stay in push_tokens.
func Queue(ctx context.Context,tx pgx.Tx,c config.Config,m Message)error{
 rows,e:=tx.Query(ctx,`SELECT p.id::text FROM push_tokens p WHERE p.user_id=$1 AND EXISTS(SELECT 1 FROM sessions se WHERE se.user_id=p.user_id AND se.family_id=p.session_family_id AND se.revoked_at IS NULL AND se.used_at IS NULL AND se.expires_at>now())`,m.UserID);if e!=nil{return e}
 var ids []string;for rows.Next(){var id string;if e=rows.Scan(&id);e!=nil{rows.Close();return e};ids=append(ids,id)};e=rows.Err();rows.Close();if e!=nil{return e}
 if m.RunAt.IsZero(){m.RunAt=time.Now()}
 for _,tokenID:=range ids{
  var id string;if e=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&id);e!=nil{return e}
  title,e:=cryptox.Seal(c.DataKey,m.Title,"jobs:"+id+":title");if e!=nil{return e}
  body,e:=cryptox.Seal(c.DataKey,m.Body,"jobs:"+id+":body");if e!=nil{return e}
  _,e=tx.Exec(ctx,`INSERT INTO jobs(id,kind,payload,priority,run_at) VALUES($1,'push_send',jsonb_build_object('tokenId',$2::text,'userId',$3::text,'kind',$4::text,'route',$5::text,'entityId',$6::text,'title',encode($7::bytea,'base64'),'body',encode($8::bytea,'base64'),'expiresAt',$9::timestamptz),$10,$11)`,id,tokenID,m.UserID,m.Kind,m.Route,m.EntityID,title,body,m.ExpiresAt,m.Priority,m.RunAt);if e!=nil{return e}
 }
 return nil
}
