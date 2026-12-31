package xendit

import (
 "bytes"
 "context"
 "crypto/subtle"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "math/big"
 "net/http"
 "net/url"
 "regexp"
 "time"
)

type Client struct{Key string; Live bool}
type HTTPError struct{Status int; Code string}
func(e *HTTPError) Error()string{return fmt.Sprintf("Xendit returned HTTP %d",e.Status)}
var httpClient=&http.Client{Timeout:12*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
func(c Client) request(ctx context.Context,method,path string,body any,dst any,key string)error{
 var reader io.Reader
 if body!=nil{b,e:=json.Marshal(body);if e!=nil{return e};reader=bytes.NewReader(b)}
 req,e:=http.NewRequestWithContext(ctx,method,"https://api.xendit.co"+path,reader);if e!=nil{return e}
 req.GetBody=nil // Never replay a create request.
 req.SetBasicAuth(c.Key,"");req.Header.Set("Accept","application/json");if body!=nil{req.Header.Set("Content-Type","application/json")};if key!=""{req.Header.Set("Idempotency-key",key)}
 res,e:=httpClient.Do(req);if e!=nil{return errors.New("Xendit connection failed")};defer res.Body.Close()
 raw,e:=io.ReadAll(io.LimitReader(res.Body,(2<<20)+1));if e!=nil||len(raw)>2<<20{return errors.New("Xendit response unreadable")}
 if res.StatusCode<200||res.StatusCode>=300{var v struct{Code string `json:"error_code"`};if json.Unmarshal(raw,&v)!=nil{return errors.New("Xendit error response invalid")};return &HTTPError{res.StatusCode,v.Code}}
 if e=json.Unmarshal(raw,dst);e!=nil{return errors.New("Xendit response invalid")};return nil
}
func VerifyToken(header,secret string)bool{return header!=""&&secret!=""&&subtle.ConstantTimeCompare([]byte(header),[]byte(secret))==1}
var sessionID=regexp.MustCompile(`^ps-[0-9a-fA-F]{24}$`)
var paymentID=regexp.MustCompile(`^py-[A-Za-z0-9][A-Za-z0-9_-]{0,123}$`)
var payoutID=regexp.MustCompile(`^disb[-_][A-Za-z0-9][A-Za-z0-9_-]{0,122}$`)
func ValidSession(id string)bool{return sessionID.MatchString(id)}
func ValidPayment(id string)bool{return paymentID.MatchString(id)}
func ValidPayout(id string)bool{return payoutID.MatchString(id)}
func Major(n int64)json.Number{return json.Number(fmt.Sprintf("%d.%02d",n/100,n%100))}
var decimal=regexp.MustCompile(`^[0-9]+(\.[0-9]{1,2})?$`)
func Centavos(n json.Number)(int64,error){
 if !decimal.MatchString(string(n)){return 0,errors.New("invalid provider amount")};r,ok:=new(big.Rat).SetString(string(n));if !ok{return 0,errors.New("invalid provider amount")};r.Mul(r,big.NewRat(100,1));if !r.IsInt()||r.Sign()<0||!r.Num().IsInt64(){return 0,errors.New("invalid provider amount")};return r.Num().Int64(),nil
}
type Amount int64
func(a *Amount) UnmarshalJSON(raw []byte)error{var n json.Number;if e:=json.Unmarshal(raw,&n);e!=nil{return e};v,e:=Centavos(n);if e==nil{*a=Amount(v)};return e}
var ErrNotReady=errors.New("provider transaction not ready")
type Fee struct{Status string `json:"status"`; Xendit *Amount `json:"xendit_fee"`; VAT *Amount `json:"value_added_tax"`; Withholding *Amount `json:"xendit_withholding_tax"`; ThirdParty *Amount `json:"third_party_withholding_tax"`}
func(f Fee) Total()(int64,error){var total int64;for _,v:=range []*Amount{f.Xendit,f.VAT,f.Withholding,f.ThirdParty}{if v==nil{return 0,ErrNotReady};if int64(*v)>int64(^uint64(0)>>1)-total{return 0,errors.New("provider fee overflow")};total+=int64(*v)};return total,nil}
type Transaction struct{ProductID string `json:"product_id"`; Type string `json:"type"`; Status string `json:"status"`; Currency string `json:"currency"`; Amount *Amount `json:"amount"`; Net *Amount `json:"net_amount"`; NetCurrency string `json:"net_amount_currency"`; Cashflow string `json:"cashflow"`; Fee Fee `json:"fee"`}
func(c Client) Transaction(ctx context.Context,id,kind string)(Transaction,error){
 if !(kind=="PAYMENT"&&ValidPayment(id)||kind=="DISBURSEMENT"&&ValidPayout(id)){return Transaction{},errors.New("invalid transaction product")}
 var out struct{HasMore bool `json:"has_more"`; Data []json.RawMessage `json:"data"`};q:=url.Values{"product_id":{id},"limit":{"10"}};if e:=c.request(ctx,http.MethodGet,"/transactions?"+q.Encode(),nil,&out,"");e!=nil{return Transaction{},e}
 var match Transaction;count:=0;for _,raw:=range out.Data{var key struct{ProductID string `json:"product_id"`;Type string `json:"type"`};if json.Unmarshal(raw,&key)!=nil{return Transaction{},errors.New("invalid transaction row")};if key.ProductID!=id||key.Type!=kind{continue};count++;if json.Unmarshal(raw,&match)!=nil{return Transaction{},errors.New("invalid matching transaction")}}
 if out.HasMore||count>1{return Transaction{},errors.New("ambiguous provider transaction")};if out.Data==nil{return Transaction{},errors.New("invalid transaction list")};if count==0||match.Status=="PENDING"{return match,ErrNotReady};return match,nil
}
