package mail

import (
 "context"
 "time"

 "ledgify/backend/internal/config"
 "ledgify/backend/internal/cryptox"
 "github.com/jackc/pgx/v5"
)

// Secrets and old contact destinations are encrypted until delivery. OTP jobs
// can include a challenge ID and an expiry so invalidated codes are not retried.
func Queue(ctx context.Context,tx pgx.Tx,c config.Config,to,subject,body,challengeID string,expires *time.Time,priority int)error{
 if to==""{return nil}
 var id string;if e:=tx.QueryRow(ctx,`SELECT gen_random_uuid()::text`).Scan(&id);e!=nil{return e}
 dest,e:=cryptox.Seal(c.DataKey,to,"jobs:"+id+":email");if e!=nil{return e}
 text,e:=cryptox.Seal(c.DataKey,body,"jobs:"+id+":body");if e!=nil{return e}
 title,e:=cryptox.Seal(c.DataKey,subject,"jobs:"+id+":subject");if e!=nil{return e}
 _,e=tx.Exec(ctx,`INSERT INTO jobs(id,kind,payload,priority) VALUES($1,'email_send',jsonb_build_object('email',encode($2::bytea,'base64'),'body',encode($3::bytea,'base64'),'subject',encode($4::bytea,'base64'),'challengeId',$5::text,'expiresAt',$6::timestamptz),$7)`,id,dest,text,title,challengeID,expires,priority);return e
}
