package sms

import (
 "context"
 "errors"
 "strings"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/rbac"
 "github.com/jackc/pgx/v5"
)

var ErrInvalidEvent=errors.New("invalid SMS event")
var ErrForbidden=errors.New("SMS permission denied")
var ErrUnknownBatch=errors.New("SMS batch not yet recorded")

// The gateway may deliver a webhook before the HTTP send response arrives.
// Return a retryable error in that case rather than losing the event.
func ApplyEvent(ctx context.Context,a auth.Service,event Event)error{
 status:="";switch event.Type{case "MESSAGE_SENT":status="sent";case "MESSAGE_DELIVERED":status="delivered";case "MESSAGE_FAILED":status="failed";case "UNKNOWN_STATE":status="unknown";default:return nil}
 if event.BatchID==""||event.SMSID==""||len(event.BatchID)>128||len(event.SMSID)>128{return ErrInvalidEvent}
 tx,e:=a.DB.Begin(ctx);if e!=nil{return e};defer tx.Rollback(context.Background())
 var id string;var recipient []byte
 e=tx.QueryRow(ctx,`SELECT id::text,recipient_encrypted FROM sms_messages WHERE batch_id=$1 FOR UPDATE`,event.BatchID).Scan(&id,&recipient)
 if errors.Is(e,pgx.ErrNoRows){return ErrUnknownBatch};if e!=nil{return e}
 expected,e:=cryptox.Open(a.Config.DataKey,recipient,"sms:"+id+":recipient");if e!=nil{return e};actual,e:=cryptox.NormalizePhone(event.Recipient);if e!=nil||actual!=expected{return ErrInvalidEvent}
 tag,e:=tx.Exec(ctx,`INSERT INTO webhook_events(provider,event_key,event_type) VALUES('mysms',$1,$2) ON CONFLICT(provider,event_key) DO NOTHING`,event.Key,event.Type);if e!=nil{return e};if tag.RowsAffected()==0{return tx.Commit(ctx)}
 // Only a delivered event can supersede a terminal failure. An unknown or
 // delayed sent event cannot move an accepted terminal state backwards.
 code:="";if status=="failed"{code="gateway_failed"}
 _,e=tx.Exec(ctx,`UPDATE sms_messages SET status=$2,provider_sms_id=$3,error_code=NULLIF($4,''),updated_at=now() WHERE id=$1 AND status<>'delivered' AND (status<>'failed' OR $2='delivered') AND (status<>'sent' OR $2 IN ('delivered','failed')) AND (provider_sms_id IS NULL OR provider_sms_id=$3)`,id,status,event.SMSID,code);if e!=nil{return e};return tx.Commit(ctx)
}

type LogEntry struct {ID string `json:"id"`; UserID *string `json:"userId"`; Kind string `json:"kind"`; Recipient string `json:"recipient"`; Status string `json:"status"`; BatchID *string `json:"batchId"`; Warning bool `json:"hasWarning"`; ErrorCode *string `json:"errorCode"`; CreatedAt time.Time `json:"createdAt"`; UpdatedAt time.Time `json:"updatedAt"`}
func MaskPhone(phone string)string{if len(phone)<10{return "••••"};return phone[:5]+strings.Repeat("•",len(phone)-9)+phone[len(phone)-4:]}
func Logs(ctx context.Context,a auth.Service,u auth.User,limit,offset int)([]LogEntry,error){
 if u.Status!="active"||u.MustChangePassword||!rbac.Allows(u.Role,"sms.read"){return nil,ErrForbidden}
 rows,e:=a.DB.Query(ctx,`SELECT id::text,user_id::text,kind,recipient_encrypted,status,batch_id,(warning_encrypted IS NOT NULL OR warning IS NOT NULL),error_code,created_at,updated_at FROM sms_messages WHERE institution_id=$1 AND kind<>'otp' ORDER BY created_at DESC,id DESC LIMIT $2 OFFSET $3`,u.InstitutionID,limit,offset);if e!=nil{return nil,e};defer rows.Close();out:=[]LogEntry{}
 for rows.Next(){var l LogEntry;var enc []byte;if e=rows.Scan(&l.ID,&l.UserID,&l.Kind,&enc,&l.Status,&l.BatchID,&l.Warning,&l.ErrorCode,&l.CreatedAt,&l.UpdatedAt);e!=nil{return nil,e};phone,e:=cryptox.Open(a.Config.DataKey,enc,"sms:"+l.ID+":recipient");if e!=nil{return nil,e};l.Recipient=MaskPhone(phone);out=append(out,l)};return out,rows.Err()
}
