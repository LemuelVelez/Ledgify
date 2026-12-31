package paymongo

import (
 "bytes"
 "context"
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "regexp"
 "strconv"
 "strings"
 "time"
)

var resourceID = regexp.MustCompile(`^[a-zA-Z0-9_]{4,128}$`)
func ValidSession(id string) bool { return strings.HasPrefix(id,"cs_") && resourceID.MatchString(id) }
func ValidPayment(id string) bool { return strings.HasPrefix(id,"pay_") && resourceID.MatchString(id) }

type Payment struct {
 ID string `json:"id"`
 Attributes struct {
  Amount int64 `json:"amount"`
  Currency string `json:"currency"`
  Status string `json:"status"`
  Fee *int64 `json:"fee"`
  Net *int64 `json:"net_amount"`
  Live *bool `json:"livemode"`
 } `json:"attributes"`
}
type Session struct {
 ID string `json:"id"`
 Attributes struct {
  URL string `json:"checkout_url"`
  Reference string `json:"reference_number"`
  Status string `json:"status"`
  Live *bool `json:"livemode"`
  Payments []Payment `json:"payments"`
 } `json:"attributes"`
}
type Client struct { Key string }
type HTTPError struct { Status int }
func(e *HTTPError) Error() string { return fmt.Sprintf("PayMongo returned HTTP %d",e.Status) }
var httpClient = &http.Client{Timeout:12*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
func(c Client) request(ctx context.Context,method,path string,body any,dst any)error{
 return c.requestWithKey(ctx,method,path,body,dst,"")
}
func(c Client) requestWithKey(ctx context.Context,method,path string,body any,dst any,key string)error{
 var reader io.Reader
 if body!=nil{b,e:=json.Marshal(body);if e!=nil{return e};reader=bytes.NewReader(b)}
 req,e:=http.NewRequestWithContext(ctx,method,"https://api.paymongo.com"+path,reader);if e!=nil{return e}
 req.SetBasicAuth(c.Key,"");req.Header.Set("Accept","application/json");if body!=nil{req.Header.Set("Content-Type","application/json")}
 if key!=""{req.Header.Set("Idempotency-Key",key)}
 res,e:=httpClient.Do(req);if e!=nil{return errors.New("PayMongo connection failed")};defer res.Body.Close()
 if res.StatusCode<200||res.StatusCode>=300{return &HTTPError{res.StatusCode}}
 raw,e:=io.ReadAll(io.LimitReader(res.Body,2<<20));if e!=nil{return errors.New("PayMongo response unreadable")}
 if e=json.Unmarshal(raw,dst);e!=nil{return errors.New("PayMongo response invalid")};return nil
}
func(c Client) Create(ctx context.Context,name,reference,returnURL string,amount int64,methods []string)(Session,error){
 var out struct{Data Session `json:"data"`}
 attributes:=map[string]any{"line_items":[]map[string]any{{"name":name,"amount":amount,"currency":"PHP","quantity":1}},"payment_method_types":methods,"success_url":returnURL+"&result=success","cancel_url":returnURL+"&result=cancel","reference_number":reference,"metadata":map[string]string{"ledgify_reference":reference}}
 e:=c.request(ctx,http.MethodPost,"/v2/checkout_sessions",map[string]any{"data":map[string]any{"attributes":attributes}},&out)
 if e!=nil{return Session{},e};u,e:=url.Parse(out.Data.Attributes.URL)
 if !ValidSession(out.Data.ID)||e!=nil||u.Scheme!="https"||u.Hostname()!="checkout.paymongo.com"||u.User!=nil||u.Port()!=""{return Session{},errors.New("PayMongo checkout response invalid")};return out.Data,nil
}
func(c Client) Retrieve(ctx context.Context,id string)(Session,error){
 if !ValidSession(id){return Session{},errors.New("invalid provider session ID")};var out struct{Data Session `json:"data"`};e:=c.request(ctx,http.MethodGet,"/v1/checkout_sessions/"+id,nil,&out);if e==nil&&out.Data.ID!=id{e=errors.New("provider session mismatch")};return out.Data,e
}
func VerifySignature(header string,body []byte,secret string,live bool,now time.Time)bool{
 parts:=map[string]string{};for _,p:=range strings.Split(header,","){k,v,ok:=strings.Cut(strings.TrimSpace(p),"=");if !ok{return false};if _,exists:=parts[k];exists{return false};parts[k]=v}
 ts,e:=strconv.ParseInt(parts["t"],10,64);if e!=nil{return false};age:=now.Unix()-ts;if age>300||age< -300{return false}
 key:="te";if live{key="li"};sig,e:=hex.DecodeString(parts[key]);if e!=nil||len(sig)!=sha256.Size{return false}
 mac:=hmac.New(sha256.New,[]byte(secret));mac.Write([]byte(parts["t"]+"."));mac.Write(body);return hmac.Equal(mac.Sum(nil),sig)
}
type Event struct { ID,Type string; Live *bool; Session Session }
func ParseEvent(raw []byte)(Event,error){
 type payload struct{Type string `json:"type"`;Live *bool `json:"livemode"`;Data Session `json:"data"`}
 var v struct{Data struct{ID string `json:"id"`;payload;Attributes payload `json:"attributes"`} `json:"data"`}
 if e:=json.Unmarshal(raw,&v);e!=nil{return Event{},e}
 p:=v.Data.payload;if p.Type=="event"||p.Type==""{p=v.Data.Attributes}
 if v.Data.ID==""||len(v.Data.ID)>128||p.Type==""{return Event{},errors.New("invalid webhook event")}
 return Event{v.Data.ID,p.Type,p.Live,p.Data},nil
}
