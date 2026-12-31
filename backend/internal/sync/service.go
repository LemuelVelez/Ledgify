package sync

import (
 "bytes"
 "context"
 "crypto/hmac"
 "encoding/json"
 "errors"
 "io"
 "time"

 "ledgify/backend/internal/auth"
 "ledgify/backend/internal/cryptox"
 "ledgify/backend/internal/jobs"
 "ledgify/backend/internal/ledger"
 "github.com/jackc/pgx/v5"
)

const MaxBatch = 50
const MaxPage = 200

type Service struct { Auth auth.Service }
type Operation struct {
 OpID string `json:"opId"`
 Entity string `json:"entity"`
 Action string `json:"action"`
 EntityID string `json:"entityId"`
 BaseVersion int64 `json:"baseVersion"`
 Payload json.RawMessage `json:"payload"`
 OccurredAt time.Time `json:"occurredAt"`
}
type Result struct {
 OpID string `json:"opId"`
 Entity string `json:"entity"`
 EntityID string `json:"entityId"`
 Status string `json:"status"`
 Code string `json:"code,omitempty"`
 Message string `json:"message,omitempty"`
 Record any `json:"record,omitempty"`
 Server any `json:"server,omitempty"`
}
type PushResponse struct { Results []Result `json:"results"` }

func strict(raw []byte,dst any)error {
 d:=json.NewDecoder(bytes.NewReader(raw));d.DisallowUnknownFields()
 if e:=d.Decode(dst);e!=nil{return ledger.Bad("Invalid operation payload")}
 if d.Decode(new(any))!=io.EOF{return ledger.Bad("Invalid operation payload")}
 return nil
}
func (op Operation) validate()error {
 if !ledger.ValidID(op.OpID)||!ledger.ValidID(op.EntityID){return ledger.Bad("Invalid operation or entity UUID")}
 if op.OccurredAt.IsZero()||op.OccurredAt.Year()<1900||op.OccurredAt.After(time.Now().Add(5*time.Minute)){return ledger.Bad("Invalid operation occurrence time")}
 if op.BaseVersion<0||op.BaseVersion>9007199254740991{return ledger.Bad("Invalid base version")}
 if len(op.Entity)==0||len(op.Entity)>32||len(op.Action)==0||len(op.Action)>32||len(op.Payload)>16384{return ledger.Bad("Invalid operation envelope")}
 var obj map[string]json.RawMessage
 if e:=strict(op.Payload,&obj);e!=nil||obj==nil{return ledger.Bad("Operation payload must be an object")}
 return nil
}
func permission(op Operation)string {
 switch op.Entity {
 case "fee": if op.Action=="create"||op.Action=="update"||op.Action=="deactivate"{return "fees.write"}
 case "member": if op.Action=="create"||op.Action=="update"||op.Action=="deactivate"{return "members.write"}
 case "payment": if op.Action=="create"{return "payments.cash"}
 case "reminder": if op.Action=="create"{return "sms.send"}
 }
 return ""
}
func(s Service) canonicalOperation(op Operation)(Operation,[]byte,error){
 // Canonical JSON key order makes retries insensitive to object ordering.
 // UseNumber prevents decimal rounding and a keyed digest protects passwords.
 d:=json.NewDecoder(bytes.NewReader(op.Payload));d.UseNumber();var payload map[string]any
 if e:=d.Decode(&payload);e!=nil{return op,nil,e}
 canonical,e:=json.Marshal(payload);if e!=nil{return op,nil,e}
 op.Payload=canonical;op.OccurredAt=op.OccurredAt.UTC()
 b,e:=json.Marshal(op);if e!=nil{return op,nil,e}
 return op,cryptox.Lookup(s.Auth.Config.LookupKey,"sync-operation-v1",string(b)),nil
}
func(s Service) Push(ctx context.Context,u auth.User,session string,ops []Operation)(PushResponse,error){
 out:=PushResponse{Results:[]Result{}}
 if e:=ledger.Permit(u,"sync.push");e!=nil{return out,e}
 if len(ops)<1||len(ops)>MaxBatch{return out,ledger.Bad("Send 1 to 50 operations per batch")}
 // Validate all envelopes before any write. Domain validation is per operation.
 for _,op:=range ops{if e:=op.validate();e!=nil{return out,e}}
 for _,op:=range ops{
  if e:=ctx.Err();e!=nil{return out,e}
  r,e:=s.apply(ctx,u,session,op);if e!=nil{return out,e}
  out.Results=append(out.Results,r)
 }
 return out,nil
}
func resultFor(op Operation)Result{return Result{OpID:op.OpID,Entity:op.Entity,EntityID:op.EntityID}}
func reject(r Result,code,message string)Result{r.Status="rejected";r.Code=code;r.Message=message;return r}
func(s Service) apply(ctx context.Context,u auth.User,session string,op Operation)(Result,error){
 result:=resultFor(op);op,digest,e:=s.canonicalOperation(op);if e!=nil{return result,e}
 l:=ledger.Service{Auth:s.Auth}
 e=l.Operation(ctx,u,session,func(work context.Context,tx pgx.Tx)error{
  // A second namespace serializes the same globally unique operation ID even
  // if two institutions submit it concurrently. No provider call is made here.
  if _,e:=tx.Exec(work,`SELECT pg_advisory_xact_lock(hashtextextended($1::text,1))`,op.OpID);e!=nil{return e}
  perm:=permission(op)
  var owner,institution string;var previousHash,ciphertext []byte
  e:=tx.QueryRow(work,`SELECT user_id::text,institution_id::text,request_hash,result_ciphertext FROM sync_operations WHERE id=$1`,op.OpID).Scan(&owner,&institution,&previousHash,&ciphertext)
  if e==nil{
   if owner!=u.ID||institution!=u.InstitutionID||!hmac.Equal(previousHash,digest)||len(ciphertext)==0{result=reject(result,"operation_id_reused","Operation identifier already used");return nil}
   raw,e:=cryptox.Open(s.Auth.Config.DataKey,ciphertext,"sync_operations:"+op.OpID+":result");if e!=nil{return e}
   d:=json.NewDecoder(bytes.NewReader([]byte(raw)));d.UseNumber()
   if e=d.Decode(&result);e!=nil{return e}
   if result.Status!="rejected"&&(perm==""||ledger.Permit(u,perm)!=nil){result=reject(resultFor(op),"forbidden","Permission denied")}
   return nil
  }
  if !errors.Is(e,pgx.ErrNoRows){return e}
  if perm==""{result=reject(result,"unsupported_operation","This operation is not supported offline")
  }else if ledger.Permit(u,perm)!=nil{result=reject(result,"forbidden","Permission denied")
  }else{
   value,opErr:=s.dispatch(work,u,session,op)
   if opErr==nil{result.Status="applied";result.Record=value
   }else{
    var domain *ledger.Error
    if !errors.As(ledger.Translate(opErr),&domain){return opErr}
    if domain.Status>=500{return opErr}
    result=reject(result,domain.Code,domain.Message)
    if domain.Code=="version_conflict"&&(op.Entity=="fee"||op.Entity=="member"){
     current,e:=l.ReadSyncRecord(work,tx,u,op.Entity,op.EntityID);if e!=nil{return e}
     result.Status="conflict";result.Server=current.Value
    }
   }
  }
  raw,e:=json.Marshal(result);if e!=nil{return e}
  ciphertext,e=cryptox.Seal(s.Auth.Config.DataKey,string(raw),"sync_operations:"+op.OpID+":result");if e!=nil{return e}
  _,e=tx.Exec(work,`INSERT INTO sync_operations(id,institution_id,user_id,entity,entity_id,action,result,request_hash,result_ciphertext) VALUES($1,$2,$3,$4,$5,$6,jsonb_build_object('status',$7::text),$8,$9)`,op.OpID,u.InstitutionID,u.ID,op.Entity,op.EntityID,op.Action,result.Status,digest,ciphertext)
  return e
 })
 return result,e
}
func(s Service) dispatch(ctx context.Context,u auth.User,session string,op Operation)(any,error){
 l:=ledger.Service{Auth:s.Auth}
 if op.Action=="create"&&op.BaseVersion!=0{return nil,ledger.Bad("A create operation requires baseVersion 0")}
 if op.Action!="create"&&op.BaseVersion<1{return nil,ledger.Bad("A positive baseVersion is required")}
 if op.Action=="deactivate"{
  var empty struct{};if e:=strict(op.Payload,&empty);e!=nil{return nil,e}
  switch op.Entity{case "fee":return l.DeactivateFee(ctx,u,session,op.EntityID,op.BaseVersion);case "member":return l.DeactivateMember(ctx,u,session,op.EntityID,op.BaseVersion)}
 }
 switch op.Entity{
 case "fee":
  var in ledger.FeeInput;if e:=strict(op.Payload,&in);e!=nil{return nil,e}
  if in.Version!=0&&in.Version!=op.BaseVersion{return nil,ledger.Bad("Payload version does not match baseVersion")};in.Version=op.BaseVersion
  if op.Action=="create"{return l.CreateFeeWithID(ctx,u,session,op.EntityID,in)}
  return l.UpdateFee(ctx,u,session,op.EntityID,in)
 case "member":
  var in ledger.MemberInput;if e:=strict(op.Payload,&in);e!=nil{return nil,e}
  if in.Version!=0&&in.Version!=op.BaseVersion{return nil,ledger.Bad("Payload version does not match baseVersion")};in.Version=op.BaseVersion
  if op.Action=="create"{return l.CreateMemberWithID(ctx,u,session,op.EntityID,in)}
  return l.UpdateMember(ctx,u,session,op.EntityID,in)
 case "payment":
  var in ledger.CashInput;if e:=strict(op.Payload,&in);e!=nil{return nil,e}
  if in.ClientOpID!=""&&in.ClientOpID!=op.OpID{return nil,ledger.Bad("Payment idempotency key must match opId")};in.ClientOpID=op.OpID
  return l.RecordCashWithID(ctx,u,session,op.EntityID,op.OccurredAt,in)
 case "reminder":
  var in jobs.ReminderInput;if e:=strict(op.Payload,&in);e!=nil{return nil,e}
  return (jobs.Service{Auth:s.Auth}).ManualReminder(ctx,u,session,in)
 }
 return nil,ledger.Bad("Unsupported sync operation")
}
