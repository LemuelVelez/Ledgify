package sms

import (
 "bytes"
 "context"
 "crypto/hmac"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "strconv"
 "strings"
 "time"

 "ledgify/backend/internal/config"
)

type Result struct { BatchID string `json:"smsBatchId"`; Success bool `json:"success"`; Warning json.RawMessage `json:"warning"` }
type DeliveryError struct { Code string; Retry bool }
func(e *DeliveryError) Error()string{return "SMS delivery: "+e.Code}
var client=&http.Client{Timeout:15*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
func Send(ctx context.Context,c config.Config,id,recipient,message string)(Result,error){
 var out struct{Data Result `json:"data"`}
 body:=struct{Recipients []string `json:"recipients"`;Message string `json:"message"`;DeviceID string `json:"deviceId,omitempty"`;SIMSlot *int `json:"simSlotIndex,omitempty"`}{[]string{recipient},message,c.MySMSDeviceID,c.MySMSSIMSlot}
 b,e:=json.Marshal(body);if e!=nil{return out.Data,e}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,c.MySMSBaseURL+"/api/v1/gateway/send-sms",bytes.NewReader(b));if e!=nil{return out.Data,&DeliveryError{"request",false}}
 req.Header.Set("Content-Type","application/json");req.Header.Set("x-api-key",c.MySMSAPIKey);req.Header.Set("Idempotency-Key",id)
 res,e:=client.Do(req);if e!=nil{return out.Data,&DeliveryError{"network",true}};defer res.Body.Close()
 if res.StatusCode<200||res.StatusCode>=300{return out.Data,&DeliveryError{"http_"+strconv.Itoa(res.StatusCode),res.StatusCode==409||res.StatusCode==429||res.StatusCode>=500}}
 raw,e:=io.ReadAll(io.LimitReader(res.Body,1<<20));if e!=nil{return out.Data,&DeliveryError{"response",true}}
 if json.Unmarshal(raw,&out)!=nil||!out.Data.Success||out.Data.BatchID==""||len(out.Data.BatchID)>128{return out.Data,&DeliveryError{"unconfirmed",true}}
 return out.Data,nil
}
func Verify(header string,body []byte,secret string,now time.Time)bool{
 fields:=map[string]string{};for _,part:=range strings.Split(header,","){k,v,ok:=strings.Cut(strings.TrimSpace(part),"=");if !ok||fields[k]!=""{return false};fields[k]=v}
 ts,e:=strconv.ParseInt(fields["t"],10,64);if e!=nil||ts<now.Unix()-300||ts>now.Unix()+300{return false}
 signature,e:=hex.DecodeString(fields["v1"]);if e!=nil||len(signature)!=sha256.Size{return false}
 mac:=hmac.New(sha256.New,[]byte(secret));mac.Write([]byte(fields["t"]+"."));mac.Write(body);return hmac.Equal(signature,mac.Sum(nil))
}
type Event struct { Type string `json:"webhookEvent"`; SMSID string `json:"smsId"`; BatchID string `json:"smsBatchId"`; Recipient string `json:"recipient"`; Status string `json:"status"`; Key string `json:"idempotencyKey"`; ErrorCode json.RawMessage `json:"errorCode"` }
func Parse(raw []byte)(Event,error){var e Event;if json.Unmarshal(raw,&e)!=nil||e.Type==""||e.Key==""||len(e.Key)>128{return e,errors.New("invalid SMS event")};return e,nil}
