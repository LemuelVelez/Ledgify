package ledger

import (
 "context"
 "strings"
 "time"
 "ledgify/backend/internal/auth"
 "github.com/jackc/pgx/v5"
)

type Fee struct {
 ID string `json:"id"`; InstitutionID string `json:"institutionId"`; Category string `json:"category"`; Name string `json:"name"`; Program string `json:"program"`; ProjectName string `json:"projectName"`; AmountCentavos int64 `json:"amountCentavos"`; DueDay int `json:"dueDay"`; Status string `json:"status"`; Version int64 `json:"version"`; UpdatedAt time.Time `json:"updatedAt"`; DeletedAt *time.Time `json:"deletedAt"`
}
type FeeInput struct {
 Category string `json:"category"`; Name string `json:"name"`; Program string `json:"program"`; ProjectName string `json:"projectName"`; AmountCentavos int64 `json:"amountCentavos"`; DueDay int `json:"dueDay"`; Status string `json:"status"`; Version int64 `json:"version"`
}
const feeCols=`id::text,institution_id::text,category,name,program,project_name,amount_centavos,due_day,status,version,updated_at,deleted_at`
func scanFee(row pgx.Row)(Fee,error){var f Fee;err:=row.Scan(&f.ID,&f.InstitutionID,&f.Category,&f.Name,&f.Program,&f.ProjectName,&f.AmountCentavos,&f.DueDay,&f.Status,&f.Version,&f.UpdatedAt,&f.DeletedAt);return f,err}
func (f *FeeInput) validate()error{
 f.Name=strings.TrimSpace(f.Name);f.ProjectName=strings.TrimSpace(f.ProjectName)
 if f.Category!="registration"&&f.Category!="monthly"&&f.Category!="project"{return Bad("Invalid fee category")}
 if !validText(f.Name,200)||!validText(f.ProjectName,200)||!validProgram(f.Program)||!ValidAmount(f.AmountCentavos)||f.DueDay<1||f.DueDay>28{return Bad("Invalid fee details")}
 if f.Status!="active"&&f.Status!="inactive"{return Bad("Invalid fee status")};return nil
}
const feeScope=`institution_id=$1 AND deleted_at IS NULL AND ($2<>'payer' OR ((status='active' AND (program='All Levels' OR program=(SELECT program FROM users WHERE id=$3 AND institution_id=$1))) OR EXISTS(SELECT 1 FROM payments p WHERE p.fee_id=fees.id AND p.payer_id=$3 AND p.deleted_at IS NULL)))`
func(s Service) Fees(ctx context.Context,u auth.User,page Page)([]Fee,error){
 if e:=Permit(u,"fees.read");e!=nil{return nil,e};if e:=page.Validate();e!=nil{return nil,e}
 rows,err:=s.Auth.DB.Query(ctx,`SELECT `+feeCols+` FROM fees WHERE `+feeScope+` ORDER BY name,id LIMIT $4 OFFSET $5`,u.InstitutionID,string(u.Role),u.ID,page.Limit,page.Offset);if err!=nil{return nil,err};defer rows.Close()
 out:=[]Fee{};for rows.Next(){f,e:=scanFee(rows);if e!=nil{return nil,e};out=append(out,f)};return out,rows.Err()
}
func(s Service) Fee(ctx context.Context,u auth.User,id string)(Fee,error){if e:=Permit(u,"fees.read");e!=nil{return Fee{},e};if e:=requireID(id);e!=nil{return Fee{},e};f,e:=scanFee(s.Auth.DB.QueryRow(ctx,`SELECT `+feeCols+` FROM fees WHERE `+feeScope+` AND id=$4`,u.InstitutionID,string(u.Role),u.ID,id));return f,Translate(e)}
func(s Service) CreateFee(ctx context.Context,u auth.User,session string,in FeeInput)(f Fee,err error){
 return s.CreateFeeWithID(ctx,u,session,"",in)
}
func(s Service) CreateFeeWithID(ctx context.Context,u auth.User,session,id string,in FeeInput)(f Fee,err error){
 if id!=""{if err=requireID(id);err!=nil{return}}
 if in.Status==""{in.Status="active"};if err=in.validate();err!=nil{return}
 err=s.write(ctx,u,session,"fees.write",func(tx pgx.Tx)error{var e error;f,e=scanFee(tx.QueryRow(ctx,`INSERT INTO fees(id,institution_id,category,name,program,project_name,amount_centavos,due_day,status) VALUES(COALESCE(NULLIF($9,'')::uuid,gen_random_uuid()),$1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+feeCols,u.InstitutionID,in.Category,in.Name,in.Program,in.ProjectName,in.AmountCentavos,in.DueDay,in.Status,id));if e!=nil{return e};return feeChanged(ctx,tx,u,f,"fee.created")});return
}
func(s Service) UpdateFee(ctx context.Context,u auth.User,session,id string,in FeeInput)(f Fee,err error){
 if err=requireID(id);err!=nil{return};if err=in.validate();err!=nil{return}
 err=s.write(ctx,u,session,"fees.write",func(tx pgx.Tx)error{
 old,e:=scanFee(tx.QueryRow(ctx,`SELECT `+feeCols+` FROM fees WHERE id=$1 AND institution_id=$2 AND deleted_at IS NULL FOR UPDATE`,id,u.InstitutionID));if e!=nil{return e};if e=expectVersion(in.Version,old.Version);e!=nil{return e}
 f,e=scanFee(tx.QueryRow(ctx,`UPDATE fees SET category=$3,name=$4,program=$5,project_name=$6,amount_centavos=$7,due_day=$8,status=$9,version=version+1,updated_at=now() WHERE id=$1 AND institution_id=$2 RETURNING `+feeCols,id,u.InstitutionID,in.Category,in.Name,in.Program,in.ProjectName,in.AmountCentavos,in.DueDay,in.Status));if e!=nil{return e};return feeChanged(ctx,tx,u,f,"fee.updated")});return
}
func(s Service) DeactivateFee(ctx context.Context,u auth.User,session,id string,version int64)(f Fee,err error){
 if err=requireID(id);err!=nil{return};err=s.write(ctx,u,session,"fees.write",func(tx pgx.Tx)error{
 old,e:=scanFee(tx.QueryRow(ctx,`SELECT `+feeCols+` FROM fees WHERE id=$1 AND institution_id=$2 AND deleted_at IS NULL FOR UPDATE`,id,u.InstitutionID));if e!=nil{return e};if e=expectVersion(version,old.Version);e!=nil{return e};if old.Status=="inactive"{f=old;return nil}
 f,e=scanFee(tx.QueryRow(ctx,`UPDATE fees SET status='inactive',version=version+1,updated_at=now() WHERE id=$1 AND institution_id=$2 RETURNING `+feeCols,id,u.InstitutionID));if e!=nil{return e};return feeChanged(ctx,tx,u,f,"fee.deactivated")});return
}
func feeChanged(ctx context.Context,tx pgx.Tx,u auth.User,f Fee,action string)error{return Audit(ctx,tx,u,action,f.ID)}
