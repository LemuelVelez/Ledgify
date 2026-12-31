package xendit

import (
 "context"
 "errors"
 "net/http"
 "net/url"
 "time"
)
type Session struct{ID string `json:"payment_session_id"`; Reference string `json:"reference_id"`; Amount *Amount `json:"amount"`; Currency string `json:"currency"`; Status string `json:"status"`; URL string `json:"payment_link_url"`; PaymentID string `json:"payment_id"`; Updated time.Time `json:"updated"`}
func(c Client) Create(ctx context.Context,name,reference,returnURL string,amount int64,channels []string)(Session,error){
 u,e:=url.Parse(returnURL);if e!=nil||u.Scheme!="https"||u.Hostname()==""||u.User!=nil||reference==""||len(reference)>64{return Session{},errors.New("invalid checkout request")}
 in:=map[string]any{"reference_id":reference,"session_type":"PAY","mode":"PAYMENT_LINK","amount":Major(amount),"currency":"PHP","country":"PH","capture_method":"AUTOMATIC","allowed_payment_channels":channels,"success_return_url":returnURL+"&result=success","cancel_return_url":returnURL+"&result=cancel","expires_at":time.Now().UTC().Add(24*time.Hour).Format(time.RFC3339),"description":name}
 var out Session;if e=c.request(ctx,http.MethodPost,"/sessions",in,&out,"");e!=nil{return Session{},e};u,e=url.Parse(out.URL)
 if !ValidSession(out.ID)||out.Reference!=reference||out.Amount==nil||int64(*out.Amount)!=amount||out.Currency!="PHP"||e!=nil||u.Scheme!="https"||u.User!=nil||u.Port()!=""{return out,errors.New("invalid checkout response")}
 host:=u.Host;if c.Live&&(host!="checkout.xendit.co"&&host!="xen.to")||!c.Live&&(host!="checkout-staging.xendit.co"&&host!="dev.xen.to"){return out,errors.New("invalid checkout destination")};return out,nil
}
func(c Client) Retrieve(ctx context.Context,id string)(Session,error){if !ValidSession(id){return Session{},errors.New("invalid provider session ID")};var out Session;e:=c.request(ctx,http.MethodGet,"/sessions/"+url.PathEscape(id),nil,&out,"");if e==nil&&out.ID!=id{e=errors.New("provider session mismatch")};return out,e}
