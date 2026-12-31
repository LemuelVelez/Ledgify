package sync

import (
 "context"
 "errors"
 "strconv"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/ledger"
 "ledgify/backend/internal/rbac"
 "github.com/jackc/pgx/v5"
)

// Cursors are decimal strings on the wire so JavaScript cannot round bigint
// sequence values. The client must store the cursor in the same transaction
// as the corresponding local changes.
type Change struct {
 Cursor string `json:"cursor"`
 Entity string `json:"entity"`
 EntityID string `json:"entityId"`
 Action string `json:"action"`
 Version int64 `json:"version"`
 Payload any `json:"payload,omitempty"`
}
type PullResponse struct {
 Cursor string `json:"cursor"`
 HasMore bool `json:"hasMore"`
 Changes []Change `json:"changes"`
 // Present for payer accounts only. Replace the server-owned fee cache with
 // this authoritative list, rather than merging out-of-scope rows into it.
 FeeSnapshot *[]ledger.Fee `json:"feeSnapshot,omitempty"`
}
type logRow struct {
 Cursor int64
 Entity, ID string
 Version int64
}

func(s Service) Pull(ctx context.Context,u auth.User,session string,cursor int64,limit int)(PullResponse,error){
 out:=PullResponse{Cursor:strconv.FormatInt(cursor,10),Changes:[]Change{}}
 if e:=ledger.Permit(u,"sync.pull");e!=nil{return out,e}
 if cursor<0||limit<1||limit>MaxPage{return out,ledger.Bad("Invalid sync cursor or page size")}
 tx,e:=s.Auth.DB.BeginTx(ctx,pgx.TxOptions{IsoLevel:pgx.ReadCommitted});if e!=nil{return out,e}
 defer tx.Rollback(context.Background())
 // All core change-log inserts acquire this lock before obtaining a sequence
 // number. A writer that allocated a lower cursor cannot commit after this
 // page's high-water mark. Use READ COMMITTED so reads after lock acquisition
 // see all committed writes, including ones that completed while we waited.
 if _,e=tx.Exec(ctx,`SELECT pg_advisory_xact_lock(hashtextextended($1::text,0))`,u.InstitutionID);e!=nil{return out,e}
 var role rbac.Role;var active bool
 e=tx.QueryRow(ctx,`SELECT role,status='active' AND deleted_at IS NULL AND NOT must_change_password AND EXISTS(SELECT 1 FROM sessions WHERE id=$3 AND user_id=users.id AND revoked_at IS NULL AND used_at IS NULL AND expires_at>now()) FROM users WHERE id=$1 AND institution_id=$2`,u.ID,u.InstitutionID,session).Scan(&role,&active)
 if errors.Is(e,pgx.ErrNoRows){return out,ledger.Forbidden()};if e!=nil{return out,e}
 if !active||role!=u.Role||!rbac.Allows(role,"sync.pull"){return out,ledger.Forbidden()}
 var high int64
 e=tx.QueryRow(ctx,`SELECT COALESCE(max(cursor),0) FROM change_log WHERE institution_id=$1`,u.InstitutionID).Scan(&high);if e!=nil{return out,e}
 if cursor>high{return out,&ledger.Error{Status:409,Code:"invalid_cursor",Message:"Sync cursor is not valid for this institution; restart from cursor 0"}}
 // SQL filters by institution and current role before loading any change data.
 // A bursar sees member events only for current or formerly visible payers;
 // a payer sees only their own member and payment events. Payer fees are
 // scoped independently because program changes can alter their visibility.
 rows,e:=tx.Query(ctx,`SELECT c.cursor,c.entity,c.entity_id::text,c.version
 FROM change_log c
 WHERE c.institution_id=$1 AND c.cursor>$4 AND c.cursor<=$5
 AND c.entity IN ('fee','member','payment')
 AND (
   $2='admin'
   OR ($2='bursar' AND (c.entity IN ('fee','payment') OR (c.entity='member' AND (c.payer_id=c.entity_id OR EXISTS(SELECT 1 FROM users m WHERE m.id=c.entity_id AND m.institution_id=$1 AND m.role='payer' AND m.deleted_at IS NULL)))))
   OR ($2='payer' AND ((c.entity='member' AND c.entity_id=$3) OR (c.entity='payment' AND c.payer_id=$3)))
 ) ORDER BY c.cursor LIMIT $6`,u.InstitutionID,string(u.Role),u.ID,cursor,high,limit+1)
 if e!=nil{return out,e}
 logs:=make([]logRow,0,limit+1)
 for rows.Next(){var c logRow;if e=rows.Scan(&c.Cursor,&c.Entity,&c.ID,&c.Version);e!=nil{rows.Close();return out,e};logs=append(logs,c)}
 e=rows.Err();rows.Close();if e!=nil{return out,e}
 out.HasMore=len(logs)>limit
 if out.HasMore{logs=logs[:limit]}
 next:=high
 if out.HasMore{next=logs[len(logs)-1].Cursor}
 out.Cursor=strconv.FormatInt(next,10)
 // Coalesce repeated mutations within this page. Hydrate the current version
 // using the scoped repository, never the stored historical JSON. If a record
 // is no longer visible, send a tombstone (no sensitive fields).
 last:=map[string]int{}
 for i,c:=range logs{last[c.Entity+":"+c.ID]=i}
 l:=ledger.Service{Auth:s.Auth}
 for i,c:=range logs{
  if last[c.Entity+":"+c.ID]!=i{continue}
  change:=Change{Cursor:strconv.FormatInt(c.Cursor,10),Entity:c.Entity,EntityID:c.ID,Version:c.Version,Action:"upsert"}
  record,err:=l.ReadSyncRecord(ctx,tx,u,c.Entity,c.ID)
  if err!=nil{
   var domain *ledger.Error
   if !errors.As(err,&domain)||domain.Status!=404{return out,err}
   change.Action="delete"
  }else{change.Version=record.Version;change.Payload=record.Value}
  out.Changes=append(out.Changes,change)
 }
 if u.Role==rbac.Payer{
  fees,e:=l.PayerFeeSnapshot(ctx,tx,u);if e!=nil{return out,e};out.FeeSnapshot=&fees
 }
 if e=tx.Commit(ctx);e!=nil{return out,e}
 return out,nil
}
