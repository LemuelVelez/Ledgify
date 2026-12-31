package xendit

import (
 "context"
 "errors"
 "net/http"
 "net/url"
 "regexp"
 "sort"
 "strings"
 "sync"
 "time"
)
var receivingCode=regexp.MustCompile(`^PH_[A-Z0-9_]{2,60}$`)
var mobileLocal=regexp.MustCompile(`^09[0-9]{9}$`)
var mobileInternational=regexp.MustCompile(`^\+?639[0-9]{9}$`)
var accountDigits=regexp.MustCompile(`^[0-9]{4,34}$`)
var mayaSavings=regexp.MustCompile(`^[0-9]{12}$`)
type Institution struct{ChannelCode string `json:"channelCode"`; Name string `json:"name"`; Type string `json:"type"`; AccountFormat string `json:"accountFormat"`; Selectable bool `json:"selectable"`; MinCentavos int64 `json:"minCentavos"`; MaxCentavos int64 `json:"maxCentavos"`; IncrementCentavos int64 `json:"incrementCentavos"`}
var channelCache struct{sync.Mutex; until time.Time; key string; entries []Institution}
func(c Client) AvailableInstitutions(ctx context.Context)([]Institution,error){
 channelCache.Lock();defer channelCache.Unlock();if channelCache.key==c.Key&&channelCache.entries!=nil&&time.Now().Before(channelCache.until){return channelCache.entries,nil}
 var rows []struct{Code string `json:"channel_code"`; Category string `json:"channel_category"`; Name string `json:"channel_name"`; Currency string `json:"currency"`; Limits struct{Min *Amount `json:"minimum"`; Max *Amount `json:"maximum"`; Increment *Amount `json:"minimum_increment"`} `json:"amount_limits"`}
 if e:=c.request(ctx,http.MethodGet,"/payouts_channels?"+url.Values{"currency":{"PHP"}}.Encode(),nil,&rows,"");e!=nil{return nil,e};if rows==nil{return nil,errors.New("invalid channel list")}
 out:=[]Institution{};seen:=map[string]bool{};for _,r:=range rows{if r.Currency!="PHP"||!receivingCode.MatchString(r.Code)||r.Name==""||r.Category!="BANK"&&r.Category!="EWALLET"{continue};if seen[r.Code]{return nil,errors.New("duplicate payout channel")};seen[r.Code]=true;i:=Institution{ChannelCode:r.Code,Name:r.Name,Type:strings.ToLower(r.Category),AccountFormat:"unsupported"}
 switch{case r.Code=="PH_GCASH"||r.Code=="PH_PAYMAYA":i.AccountFormat="ph_mobile_local";case r.Category=="BANK"&&strings.HasPrefix(r.Name,"Maya Bank"):i.AccountFormat="maya_bank_12";case r.Category=="BANK":i.AccountFormat="bank_digits"}
 if r.Limits.Min!=nil&&r.Limits.Max!=nil&&r.Limits.Increment!=nil{ i.MinCentavos=int64(*r.Limits.Min);i.MaxCentavos=int64(*r.Limits.Max);i.IncrementCentavos=int64(*r.Limits.Increment);i.Selectable=i.AccountFormat!="unsupported"&&i.MaxCentavos>0&&i.MaxCentavos>=i.MinCentavos&&i.IncrementCentavos>0 };out=append(out,i)}
 sort.Slice(out,func(i,j int)bool{if out[i].Type!=out[j].Type{return out[i].Type<out[j].Type};if out[i].Name!=out[j].Name{return out[i].Name<out[j].Name};return out[i].ChannelCode<out[j].ChannelCode});channelCache.key=c.Key;channelCache.entries=out;channelCache.until=time.Now().Add(15*time.Minute);return out,nil
}
func(i Institution) NormalizeAccountNumber(number string)(string,error){
 number=strings.TrimSpace(number)
 if !i.Selectable{return "",errors.New("Account format is not supported for this institution")}
 switch i.AccountFormat{
 case "ph_mobile_local":
  number=strings.ReplaceAll(strings.ReplaceAll(number," ",""),"-","")
  if mobileInternational.MatchString(number){number="0"+strings.TrimPrefix(number,"+")[2:]}
  if !mobileLocal.MatchString(number){return "",errors.New("Enter the registered Philippine mobile number (09XXXXXXXXX or +639XXXXXXXXX)")}
 case "maya_bank_12":
  if !mayaSavings.MatchString(number){return "",errors.New("Enter the 12-digit Maya Bank account number, not the wallet mobile number")}
 case "bank_digits":
  if !accountDigits.MatchString(number){return "",errors.New("Enter the bank account number using 4 to 34 digits, including leading zeroes")}
 default:return "",errors.New("Account format is not supported for this institution")
 }
 return number,nil
}
