package auth

import (
	"context"

	"ledgify/backend/internal/cryptox"
)

// AllowAttempt uses database counters so restarts and multiple API instances do
// not bypass limits. The stored keys contain neither an email nor an IP address.
func (s Service) AllowAttempt(ctx context.Context, keys ...string) (bool,error) {
	hashes:=make([][]byte,0,len(keys))
	for _,key:=range keys { hashes=append(hashes,cryptox.Lookup(s.Config.LookupKey,"auth-rate",key)) }
	tx,err:=s.DB.Begin(ctx);if err!=nil{return false,err};defer tx.Rollback(ctx)
	allowed:=true
	for _,hash:=range hashes {
		var count int
		err=tx.QueryRow(ctx,`INSERT INTO auth_rate_limits(key_hash,attempts,expires_at) VALUES($1,1,now()+interval '1 minute')
			ON CONFLICT(key_hash) DO UPDATE SET attempts=CASE WHEN auth_rate_limits.expires_at<=now() THEN 1 ELSE least(auth_rate_limits.attempts+1,6) END,
			expires_at=CASE WHEN auth_rate_limits.expires_at<=now() THEN now()+interval '1 minute' ELSE auth_rate_limits.expires_at END RETURNING attempts`,hash).Scan(&count)
		if err!=nil{return false,err};if count>5{allowed=false;break}
	}
	if err=tx.Commit(ctx);err!=nil{return false,err};return allowed,nil
}
