package config

import (
 "encoding/base64"
 "fmt"
 "net/url"
 "os"
 "strings"
 "time"
)

type Config struct { Environment, Port, DatabaseURL, JWTSecret, AdminEmail, AdminPassword string; Origins []string; AccessTTL, RefreshTTL time.Duration; DataKey, LookupKey []byte }
func Load() (Config,error) {
 var c Config
 required:=func(k string)(string,error){ v:=os.Getenv(k); if strings.TrimSpace(v)=="" || strings.Contains(v,"CHANGE_ME") { return "",fmt.Errorf("invalid %s",k) }; return v,nil }
 for _,p:=range []struct{k string; v *string}{{"APP_ENV",&c.Environment},{"PORT",&c.Port},{"DATABASE_URL",&c.DatabaseURL},{"JWT_SECRET",&c.JWTSecret},{"BOOTSTRAP_ADMIN_EMAIL",&c.AdminEmail},{"BOOTSTRAP_ADMIN_PASSWORD",&c.AdminPassword}} {v,e:=required(p.k);if e!=nil{return c,e};*p.v=v}
 if len(c.JWTSecret)<64{return c,fmt.Errorf("invalid JWT_SECRET")}; if len(c.AdminPassword)<12{return c,fmt.Errorf("invalid BOOTSTRAP_ADMIN_PASSWORD")}
 u,e:=url.Parse(c.DatabaseURL);if e!=nil || (u.Scheme!="postgres" && u.Scheme!="postgresql") || (c.Environment=="production" && u.Query().Get("sslmode")=="disable"){return c,fmt.Errorf("invalid DATABASE_URL")}
 for _,p:=range []struct{k string; v *time.Duration; max time.Duration}{{"ACCESS_TOKEN_TTL",&c.AccessTTL,15*time.Minute},{"REFRESH_TOKEN_TTL",&c.RefreshTTL,720*time.Hour}} {v,e:=required(p.k);if e!=nil{return c,e};d,e:=time.ParseDuration(v);if e!=nil || d<=0 || d>p.max{return c,fmt.Errorf("invalid %s",p.k)};*p.v=d}
 for _,p:=range []struct{k string; v *[]byte}{{"DATA_ENCRYPTION_KEY",&c.DataKey},{"LOOKUP_HMAC_KEY",&c.LookupKey}} {v,e:=required(p.k);if e!=nil{return c,e};b,e:=base64.StdEncoding.DecodeString(v);if e!=nil || len(b)!=32{return c,fmt.Errorf("invalid %s",p.k)};*p.v=b}
 origins,e:=required("CORS_ALLOWED_ORIGINS");if e!=nil{return c,e};for _,s:=range strings.Split(origins,","){s=strings.TrimSpace(s);u,e:=url.Parse(s);if e!=nil || u.Host=="" || (u.Scheme!="https" && (c.Environment=="production" || u.Scheme!="http")) || u.Path!="" || u.RawQuery!="" || u.Fragment!="" {return c,fmt.Errorf("invalid CORS_ALLOWED_ORIGINS")};c.Origins=append(c.Origins,s)}
 return c,nil
}
