package push

import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/url"
 "strconv"
 "strings"
 "sync"
 "time"

 "ledgify/backend/internal/config"
 "github.com/golang-jwt/jwt/v5"
)

const oauthURL="https://oauth2.googleapis.com/token"
const messagingScope="https://www.googleapis.com/auth/firebase.messaging"
var client=&http.Client{Timeout:15*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
var access struct{sync.Mutex;token,project,email string;expires time.Time}

type DeliveryError struct{Code string;Retry bool;RetryAfter time.Duration;InvalidToken bool}
func(e *DeliveryError) Error()string{return "push delivery: "+e.Code}
func retryAfter(h string)time.Duration{
 if n,e:=strconv.ParseInt(strings.TrimSpace(h),10,64);e==nil&&n>=0{if n>int64((1<<63-1)/time.Second){return time.Duration(1<<63-1)};return time.Duration(n)*time.Second}
 if t,e:=http.ParseTime(h);e==nil&&t.After(time.Now()){return time.Until(t)};return 0
}
func httpError(res *http.Response)*DeliveryError{
 return &DeliveryError{Code:"http_"+strconv.Itoa(res.StatusCode),Retry:res.StatusCode==401||res.StatusCode==429||res.StatusCode>=500,RetryAfter:retryAfter(res.Header.Get("Retry-After"))}
}
func readResponse(res *http.Response)([]byte,error){
 raw,e:=io.ReadAll(io.LimitReader(res.Body,(1<<20)+1));if e!=nil||len(raw)>1<<20{return nil,&DeliveryError{Code:"response",Retry:true}};return raw,nil
}
func accessToken(ctx context.Context,c config.Config)(string,error){
 access.Lock();defer access.Unlock()
 now:=time.Now();if access.token!=""&&access.project==c.FCMProjectID&&access.email==c.FCMClientEmail&&now.Add(time.Minute).Before(access.expires){return access.token,nil}
 claims:=jwt.MapClaims{"iss":c.FCMClientEmail,"scope":messagingScope,"aud":oauthURL,"iat":now.Unix(),"exp":now.Add(time.Hour).Unix()}
 assertion,e:=jwt.NewWithClaims(jwt.SigningMethodRS256,claims).SignedString(c.FCMPrivateKey);if e!=nil{return "",&DeliveryError{Code:"signing"}}
 form:=url.Values{"grant_type":{"urn:ietf:params:oauth:grant-type:jwt-bearer"},"assertion":{assertion}}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,oauthURL,strings.NewReader(form.Encode()));if e!=nil{return "",&DeliveryError{Code:"request"}}
 req.Header.Set("Content-Type","application/x-www-form-urlencoded")
 res,e:=client.Do(req);if e!=nil{return "",&DeliveryError{Code:"network",Retry:true}};defer res.Body.Close()
 if res.StatusCode<200||res.StatusCode>=300{return "",httpError(res)}
 raw,e:=readResponse(res);if e!=nil{return "",e}
 var out struct{AccessToken string `json:"access_token"`;ExpiresIn int64 `json:"expires_in"`}
 if json.Unmarshal(raw,&out)!=nil||out.AccessToken==""||out.ExpiresIn<=60||out.ExpiresIn>86400{return "",&DeliveryError{Code:"oauth_response",Retry:true}}
 access.token=out.AccessToken;access.project=c.FCMProjectID;access.email=c.FCMClientEmail;access.expires=now.Add(time.Duration(out.ExpiresIn)*time.Second);return access.token,nil
}
func clearAccess(token string){access.Lock();defer access.Unlock();if access.token==token{access.token="";access.expires=time.Time{}}}

func Send(ctx context.Context,c config.Config,token,title,body string,data map[string]string,ttl time.Duration)error{
 bearer,e:=accessToken(ctx,c);if e!=nil{return e}
 seconds:=int64(ttl/time.Second);if seconds<0{seconds=0};if seconds>2419200{seconds=2419200}
 payload:=map[string]any{"message":map[string]any{"token":token,"notification":map[string]string{"title":title,"body":body},"data":data,"android":map[string]any{"priority":"HIGH","ttl":strconv.FormatInt(seconds,10)+"s","notification":map[string]string{"channel_id":"default"}}}}
 raw,e:=json.Marshal(payload);if e!=nil{return &DeliveryError{Code:"request"}}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,"https://fcm.googleapis.com/v1/projects/"+url.PathEscape(c.FCMProjectID)+"/messages:send",bytes.NewReader(raw));if e!=nil{return &DeliveryError{Code:"request"}}
 req.Header.Set("Content-Type","application/json");req.Header.Set("Authorization","Bearer "+bearer)
 res,e:=client.Do(req);if e!=nil{return &DeliveryError{Code:"network",Retry:true}};defer res.Body.Close()
 if res.StatusCode==401{clearAccess(bearer)}
 if res.StatusCode>=200&&res.StatusCode<300{return nil}
 delivery:=httpError(res)
 raw,e=readResponse(res);if e!=nil{return delivery}
 var out struct{Error struct{Details []struct{Type string `json:"@type"`;ErrorCode string `json:"errorCode"`} `json:"details"`} `json:"error"`}
 if json.Unmarshal(raw,&out)==nil{for _,detail:=range out.Error.Details{if detail.Type!="type.googleapis.com/google.firebase.fcm.v1.FcmError"{continue};switch detail.ErrorCode{
 case "UNREGISTERED":if res.StatusCode==404{delivery.Code=detail.ErrorCode;delivery.InvalidToken=true;delivery.Retry=false}
 case "SENDER_ID_MISMATCH":if res.StatusCode==403{delivery.Code=detail.ErrorCode;delivery.InvalidToken=true;delivery.Retry=false}
 case "INVALID_ARGUMENT","QUOTA_EXCEEDED","UNAVAILABLE","INTERNAL","THIRD_PARTY_AUTH_ERROR","UNSPECIFIED_ERROR":delivery.Code=detail.ErrorCode
 };break}}
 return delivery
}
