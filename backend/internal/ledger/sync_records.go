package ledger

import (
 "context"

 "ledgify/backend/internal/auth"
 "github.com/jackc/pgx/v5"
)

// SyncRecord hydrates current records under the same authorization rules as
// REST reads. Historical change payloads are never returned to clients.
type SyncRecord struct {
 Version int64
 Value any
}

func(s Service) ReadSyncRecord(ctx context.Context,tx pgx.Tx,u auth.User,entity,id string)(SyncRecord,error){
 if err:=requireID(id);err!=nil{return SyncRecord{},err}
 switch entity {
 case "fee":
  if e:=Permit(u,"fees.read");e!=nil{return SyncRecord{},e}
  f,e:=scanFee(tx.QueryRow(ctx,`SELECT `+feeCols+` FROM fees WHERE `+feeScope+` AND id=$4`,u.InstitutionID,string(u.Role),u.ID,id))
  return SyncRecord{Version:f.Version,Value:f},Translate(e)
 case "member":
  if e:=Permit(u,"members.read");e!=nil{return SyncRecord{},e}
  m,e:=s.scanMember(tx.QueryRow(ctx,`SELECT `+memberCols+` FROM users WHERE `+memberScope+` AND id=$4`,u.InstitutionID,string(u.Role),u.ID,id))
  return SyncRecord{Version:m.Version,Value:m},Translate(e)
 case "payment":
  if e:=Permit(u,"payments.read");e!=nil{return SyncRecord{},e}
  p,e:=scanPayment(tx.QueryRow(ctx,`SELECT `+paymentCols+paymentFrom+` AND p.id=$4`,u.InstitutionID,string(u.Role),u.ID,id))
  return SyncRecord{Version:p.Version,Value:p},Translate(e)
 default:
  return SyncRecord{},Bad("Unsupported sync record type")
 }
}

// Payer fee visibility depends on the payer's current program, fee status and
// historical payments, not just a fee's own version. A scoped authoritative
// snapshot prevents stale or newly applicable fees from being missed.
func(s Service) PayerFeeSnapshot(ctx context.Context,tx pgx.Tx,u auth.User)([]Fee,error){
 if u.Role!="payer"{return nil,Forbidden()}
 if e:=Permit(u,"fees.read");e!=nil{return nil,e}
 rows,e:=tx.Query(ctx,`SELECT `+feeCols+` FROM fees WHERE `+feeScope+` ORDER BY id`,u.InstitutionID,string(u.Role),u.ID)
 if e!=nil{return nil,e};defer rows.Close()
 out:=[]Fee{}
 for rows.Next(){f,e:=scanFee(rows);if e!=nil{return nil,e};out=append(out,f)}
 return out,rows.Err()
}
