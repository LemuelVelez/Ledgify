package paymongo

import (
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "strings"
)

type TransferAccount struct { Number string `json:"number"`; Name string `json:"name"`; BIC string `json:"bic"` }
type Wallet struct {
 ID string `json:"id"`; Live *bool `json:"livemode"`; Status string `json:"status"`
 Balance struct { Available *int64 `json:"available"` } `json:"balance"`
 Account struct { Provider string `json:"provider"`; Number string `json:"account_number"`; Name string `json:"account_name"`; Currency string `json:"currency"` } `json:"account"`
}
func(c Client) Wallet(ctx context.Context,number string,live bool)(Wallet,error){
 var list struct{Data []Wallet `json:"data"`}
 if e:=c.request(ctx,http.MethodGet,"/v2/wallets?include=account&include=balance",nil,&list);e!=nil{return Wallet{},e}
 for _,w:=range list.Data{if w.Account.Number!=number{continue};if w.Live==nil||*w.Live!=live||w.Status!="activated"||w.Account.Currency!="PHP"||w.Account.Provider!="paymongo"||w.Account.Name==""||w.Balance.Available==nil||*w.Balance.Available<0{return Wallet{},errors.New("wallet is not available")};return w,nil}
 return Wallet{},errors.New("configured wallet not found")
}
// Only provider_code is used for authorization; return the original institution
// objects to the client rather than guessing unpublished display/type fields.
func(c Client) Institutions(ctx context.Context,rail string)([]json.RawMessage,error){
 if rail!="instapay"&&rail!="pesonet"{return nil,errors.New("invalid rail")}
 var raw json.RawMessage
 if e:=c.request(ctx,http.MethodGet,"/v2/transfers/receiving_institutions?provider="+rail,nil,&raw);e!=nil{return nil,e}
 var rows []json.RawMessage
 if e:=json.Unmarshal(raw,&rows);e!=nil{var env struct{Data []json.RawMessage `json:"data"`};if e=json.Unmarshal(raw,&env);e!=nil{return nil,e};rows=env.Data}
 if rows==nil{return nil,errors.New("invalid institution list")};return rows,nil
}
func ContainsInstitution(rows []json.RawMessage,bic string)bool{for _,row:=range rows{var v struct{Code string `json:"provider_code"`};if json.Unmarshal(row,&v)==nil&&v.Code!=""&&v.Code==bic{return true}};return false}
func ValidTransferID(id string)bool{return strings.HasPrefix(id,"tr_")&&resourceID.MatchString(id)}
type Transfer struct {
 ID string `json:"id"`; Live *bool `json:"livemode"`; Status string `json:"status"`; Provider string `json:"provider"`; Currency string `json:"currency"`; Reference string `json:"reference_number"`; BatchID string `json:"batch_transfer_id"`; Amount int64 `json:"amount"`; Fee json.RawMessage `json:"fee"`; Source TransferAccount `json:"source_account"`; Destination TransferAccount `json:"destination_account"`
}
type TransferInput struct {
 Provider string `json:"provider"`; Amount int64 `json:"amount"`; Currency string `json:"currency"`; Purpose string `json:"purpose"`; Description string `json:"description"`; Reference string `json:"reference_number"`; Source TransferAccount `json:"source_account"`; Destination TransferAccount `json:"destination_account"`; Callback string `json:"callback_url"`; Metadata map[string]string `json:"metadata"`
}
func(c Client) CreateTransfer(ctx context.Context,in TransferInput)(Transfer,error){
 var out struct{Data struct{ID string `json:"id"`;Transfers []Transfer `json:"transfers"`} `json:"data"`}
 e:=c.requestWithKey(ctx,http.MethodPost,"/v2/batch_transfers",map[string]any{"transfers":[]TransferInput{in}},&out,in.Reference)
 if e!=nil{return Transfer{},e};if len(out.Data.Transfers)!=1||out.Data.ID==""{return Transfer{},errors.New("unrecognized transfer response")};t:=out.Data.Transfers[0];if !ValidTransferID(t.ID)||t.BatchID!=out.Data.ID{return Transfer{},errors.New("invalid transfer identifiers")};return t,nil
}
func(c Client) RetrieveTransfer(ctx context.Context,id string)(Transfer,error){
 if !ValidTransferID(id){return Transfer{},errors.New("invalid transfer ID")};var out struct{Data Transfer `json:"data"`};e:=c.request(ctx,http.MethodGet,"/v2/transfers/"+id,nil,&out);if e==nil&&out.Data.ID!=id{e=errors.New("transfer ID mismatch")};return out.Data,e
}

// FindTransferByReference uses PayMongo's documented reference_number filter.
// A missing or non-unique result is never evidence that funds were not sent.
func(c Client) FindTransferByReference(ctx context.Context,reference string)(Transfer,error){
 if reference==""||len(reference)>128{return Transfer{},errors.New("invalid transfer reference")}
 q:=url.Values{"reference_number":{reference},"limit":{"2"}}
 var raw json.RawMessage
 if e:=c.request(ctx,http.MethodGet,"/v2/transfers?"+q.Encode(),nil,&raw);e!=nil{return Transfer{},e}
 var rows []Transfer
 if e:=json.Unmarshal(raw,&rows);e!=nil{var envelope struct{Data []Transfer `json:"data"`};if e=json.Unmarshal(raw,&envelope);e!=nil{return Transfer{},e};rows=envelope.Data}
 if len(rows)!=1||rows[0].Reference!=reference||!ValidTransferID(rows[0].ID){return Transfer{},errors.New("transfer reference not uniquely resolved")}
 // Retrieve the canonical individual transfer rather than using the list item.
 return c.RetrieveTransfer(ctx,rows[0].ID)
}
