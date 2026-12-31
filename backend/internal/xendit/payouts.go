package xendit

import (
 "context"
 "encoding/json"
 "errors"
 "net/http"
 "net/url"
 "unicode/utf8"
)
type ChannelProperties struct{Number string `json:"account_number"`; Name string `json:"account_holder_name"`}
type Destination struct{ChannelCode string; Number string; Name string}
type Payout struct{ID string `json:"id"`; Reference string `json:"reference_id"`; ChannelCode string `json:"channel_code"`; Properties ChannelProperties `json:"channel_properties"`; Amount *Amount `json:"amount"`; Currency string `json:"currency"`; Status string `json:"status"`; FailureCode string `json:"failure_code"`}
func(c Client) Balance(ctx context.Context)(int64,error){var out struct{Balance *Amount `json:"balance"`};q:=url.Values{"account_type":{"CASH"},"currency":{"PHP"}};if e:=c.request(ctx,http.MethodGet,"/balance?"+q.Encode(),nil,&out,"");e!=nil{return 0,e};if out.Balance==nil{return 0,errors.New("missing provider balance")};return int64(*out.Balance),nil}
func(c Client) CreatePayout(ctx context.Context,reference string,dest Destination,amount int64,description string,metadata map[string]string)(Payout,error){
 var out Payout;if reference==""||len(reference)>100||utf8.RuneCountInString(description)>100||utf8.RuneCountInString(dest.Name)>100{return out,errors.New("invalid payout request")};in:=map[string]any{"reference_id":reference,"channel_code":dest.ChannelCode,"channel_properties":ChannelProperties{Number:dest.Number,Name:dest.Name},"amount":Major(amount),"currency":"PHP","description":description,"metadata":metadata};e:=c.request(ctx,http.MethodPost,"/v2/payouts",in,&out,reference);return out,e
}
func(c Client) RetrievePayout(ctx context.Context,id string)(Payout,error){if !ValidPayout(id){return Payout{},errors.New("invalid payout ID")};var out Payout;e:=c.request(ctx,http.MethodGet,"/v2/payouts/"+url.PathEscape(id),nil,&out,"");if e==nil&&out.ID!=id{e=errors.New("provider payout mismatch")};return out,e}
func(c Client) FindPayoutByReference(ctx context.Context,reference string)(Payout,error){
 if reference==""||len(reference)>100{return Payout{},errors.New("invalid payout reference")};q:=url.Values{"reference_id":{reference},"limit":{"2"}};var raw json.RawMessage;if e:=c.request(ctx,http.MethodGet,"/v2/payouts?"+q.Encode(),nil,&raw,"");e!=nil{return Payout{},e};var rows []Payout
 if e:=json.Unmarshal(raw,&rows);e!=nil{var env struct{Data []Payout `json:"data"`; HasMore bool `json:"has_more"`};if e=json.Unmarshal(raw,&env);e!=nil||env.HasMore{return Payout{},errors.New("ambiguous payout lookup")};rows=env.Data}
 if len(rows)!=1||rows[0].Reference!=reference||!ValidPayout(rows[0].ID){return Payout{},errors.New("payout reference not uniquely resolved")};return c.RetrievePayout(ctx,rows[0].ID)
}
func DefinitiveRejection(err error)bool{var e *HTTPError;if !errors.As(err,&e){return false};if e.Status==401||e.Status==403{return true};if e.Status!=400{return false};switch e.Code{case "API_VALIDATION_ERROR","CHANNEL_CODE_NOT_SUPPORTED","MINIMUM_TRANSFER_LIMIT_ERROR","MAXIMUM_TRANSFER_LIMIT_ERROR","AMOUNT_INCREMENT_NOT_SUPPORTED":return true};return false}
