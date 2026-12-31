package config

import (
	"encoding/base64"
 "encoding/json"
 "crypto/rsa"
 "unicode"
 "github.com/golang-jwt/jwt/v5"
	"fmt"
	"net"
	"net/mail"
	"net/url"
 "path/filepath"
	"os"
	"strconv"
	"strings"
	"time"

	"ledgify/backend/internal/cryptox"
 "github.com/joho/godotenv"
 "errors"
)

type Config struct {
	Environment, Port, DatabaseURL, JWTSecret, AdminEmail, AdminPassword, AdminPhone string
	PublicAPIURL, AppDeepLink string
	Origins []string
	TrustedProxies []*net.IPNet
	AccessTTL, RefreshTTL time.Duration
	DataKey, LookupKey []byte
 PayMongoKey, PayMongoWebhookSecret string
 PayMongoLive, CommissionAppliesToCash bool
 PayMongoMethods []string
 CommissionBPS int
 WalletAccountNumber string
 TransferFee int64
 MySMSBaseURL, MySMSAPIKey, MySMSWebhookSecret, MySMSDeviceID string
 MySMSSIMSlot *int
 GmailUser, GmailAppPassword string
 FCMProjectID, FCMClientEmail string
 FCMPrivateKey *rsa.PrivateKey
 OTPKey []byte
 OTPTTL time.Duration
}

func invalid(name string) error { return fmt.Errorf("invalid %s", name) }

func required(name string) (string, error) {
	v := os.Getenv(name)
	if strings.TrimSpace(v) == "" || strings.Contains(v, "CHANGE_ME") { return "", invalid(name) }
	return v, nil
}

// LoadDatabase reads only the variables required by schema commands.
func LoadDatabase() (Config, error) {
 var c Config
 // Root commands load the single repository-root .env. The legacy backend
 // entrypoints and container work directory resolve the same file one level up.
 // Coolify injects environment variables directly; they take priority over the file.
 cwd, err := os.Getwd()
 if err != nil { return c, errors.New("could not determine working directory") }
 root := cwd
 if filepath.Base(cwd) == "backend" {
  root = filepath.Dir(cwd)
 }
 if err := godotenv.Load(filepath.Join(root, ".env")); err != nil && !errors.Is(err, os.ErrNotExist) { return c, errors.New("invalid root .env") }
 c.Environment = os.Getenv("APP_ENV")
 c.DatabaseURL, err = required("DATABASE_URL"); if err != nil { return c, err }
 u, err := url.Parse(c.DatabaseURL)
 if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Path == "" || u.Path == "/" { return c, invalid("DATABASE_URL") }
 if c.Environment == "production" {
  if u.Query().Get("sslmode") != "verify-full" { return c, invalid("DATABASE_URL sslmode (production requires verify-full)") }
 }
 return c, nil
}

func loadKeys(c *Config) error {
 for _, p := range []struct{ name string; dst *[]byte }{{"DATA_ENCRYPTION_KEY", &c.DataKey}, {"LOOKUP_HMAC_KEY", &c.LookupKey}} {
  v, err := required(p.name); if err != nil { return err }
  b, err := base64.StdEncoding.DecodeString(v); if err != nil || len(b) != 32 { return invalid(p.name) }; *p.dst = b
 }
 if string(c.DataKey)==string(c.LookupKey) { return invalid("LOOKUP_HMAC_KEY (must be independent)") }
 return nil
}

func LoadSeed() (Config, error) {
 c, err := LoadDatabase(); if err != nil { return c, err }
 c.AdminEmail, err = required("BOOTSTRAP_ADMIN_EMAIL"); if err != nil { return c, err }
 c.AdminPassword, err = required("BOOTSTRAP_ADMIN_PASSWORD"); if err != nil { return c, err }
 if len(c.AdminPassword) < 12 || len(c.AdminPassword) > 1024 { return c, invalid("BOOTSTRAP_ADMIN_PASSWORD") }
 c.AdminEmail = strings.ToLower(strings.TrimSpace(c.AdminEmail))
 address, err := mail.ParseAddress(c.AdminEmail)
 if err != nil || address.Address != c.AdminEmail || len(c.AdminEmail) > 254 { return c, invalid("BOOTSTRAP_ADMIN_EMAIL") }
 c.AdminPhone, err = cryptox.NormalizePhone(os.Getenv("BOOTSTRAP_ADMIN_PHONE")); if err != nil { return c, invalid("BOOTSTRAP_ADMIN_PHONE") }
 if err = loadKeys(&c); err != nil { return c, err }
 return c, nil
}

func Load() (Config, error) {
 c, err := LoadDatabase(); if err != nil { return c, err }
 for _, p := range []struct{ name string; dst *string }{
  {"APP_ENV", &c.Environment}, {"PORT", &c.Port}, {"JWT_SECRET", &c.JWTSecret},
  {"PUBLIC_API_URL", &c.PublicAPIURL}, {"APP_DEEP_LINK", &c.AppDeepLink},
 } {
  v, err := required(p.name); if err != nil { return c, err }; *p.dst = v
 }
 if c.Environment != "development" && c.Environment != "production" && c.Environment != "test" { return c, invalid("APP_ENV") }
 port, err := strconv.Atoi(c.Port); if err != nil || port < 1 || port > 65535 { return c, invalid("PORT") }
 if len(c.JWTSecret) < 64 { return c, invalid("JWT_SECRET") }
	api, err := url.Parse(c.PublicAPIURL)
	if err != nil || api.Host == "" || api.User != nil || api.RawQuery != "" || api.Fragment != "" || (api.Path != "" && api.Path != "/") || (api.Scheme != "https" && (c.Environment == "production" || api.Scheme != "http")) { return c, invalid("PUBLIC_API_URL") }
	c.PublicAPIURL = strings.TrimRight(c.PublicAPIURL, "/")
	if c.AppDeepLink != "ledgify://" { return c, invalid("APP_DEEP_LINK") }
	for _, p := range []struct{ name string; dst *time.Duration; max time.Duration }{
		{"ACCESS_TOKEN_TTL", &c.AccessTTL, 15*time.Minute}, {"REFRESH_TOKEN_TTL", &c.RefreshTTL, 720*time.Hour},
	} {
		v, err := required(p.name); if err != nil { return c, err }
		d, err := time.ParseDuration(v); if err != nil || d <= 0 || d > p.max { return c, invalid(p.name) }; *p.dst = d
	}
	if c.RefreshTTL <= c.AccessTTL { return c, invalid("REFRESH_TOKEN_TTL") }
 if err = loadKeys(&c); err != nil { return c, err }
	origins, err := required("CORS_ALLOWED_ORIGINS"); if err != nil { return c, err }
	for _, origin := range strings.Split(origins, ",") {
		origin = strings.TrimSpace(origin)
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && (c.Environment == "production" || u.Scheme != "http")) { return c, invalid("CORS_ALLOWED_ORIGINS") }
		c.Origins = append(c.Origins, origin)
	}
 // Trust forwarded client addresses only from explicitly configured proxy networks.
 if value := strings.TrimSpace(os.Getenv("TRUSTED_PROXY_CIDRS")); value != "" {
  for _, raw := range strings.Split(value, ",") {
   _, network, err := net.ParseCIDR(strings.TrimSpace(raw))
   if err != nil { return c, invalid("TRUSTED_PROXY_CIDRS") }
   ones, _ := network.Mask.Size()
   if ones == 0 { return c, invalid("TRUSTED_PROXY_CIDRS (all-address ranges are not allowed)") }
   c.TrustedProxies = append(c.TrustedProxies, network)
  }
 }
 for _,p:=range []struct{name string;dst *string}{{"PAYMONGO_SECRET_KEY",&c.PayMongoKey},{"PAYMONGO_WEBHOOK_SECRET",&c.PayMongoWebhookSecret}}{v,e:=required(p.name);if e!=nil{return c,e};*p.dst=v}
 for _,p:=range []struct{name string;dst *bool}{{"PAYMONGO_LIVE_MODE",&c.PayMongoLive},{"COMMISSION_APPLIES_TO_CASH",&c.CommissionAppliesToCash}}{v,e:=required(p.name);if e!=nil{return c,e};b,e:=strconv.ParseBool(v);if e!=nil{return c,invalid(p.name)};*p.dst=b}
 prefix:="sk_test_";if c.PayMongoLive{prefix="sk_live_"};if !strings.HasPrefix(c.PayMongoKey,prefix){return c,invalid("PAYMONGO_SECRET_KEY mode")}
 methods,e:=required("PAYMONGO_PAYMENT_METHODS");if e!=nil{return c,e};seen:=map[string]bool{};for _,m:=range strings.Split(methods,","){m=strings.TrimSpace(m);if m==""||seen[m]{return c,invalid("PAYMONGO_PAYMENT_METHODS")};seen[m]=true;c.PayMongoMethods=append(c.PayMongoMethods,m)}
 rate,e:=required("PLATFORM_COMMISSION_BPS");if e!=nil{return c,e};c.CommissionBPS,e=strconv.Atoi(rate);if e!=nil||c.CommissionBPS<0||c.CommissionBPS>10000{return c,invalid("PLATFORM_COMMISSION_BPS")}
 c.WalletAccountNumber=strings.TrimSpace(os.Getenv("PAYMONGO_WALLET_ACCOUNT_NUMBER"));if strings.Contains(c.WalletAccountNumber,"CHANGE_ME"){return c,invalid("PAYMONGO_WALLET_ACCOUNT_NUMBER")}
 fee,e:=required("PAYOUT_TRANSFER_FEE_CENTAVOS");if e!=nil{return c,e};c.TransferFee,e=strconv.ParseInt(fee,10,64);if e!=nil||c.TransferFee<0||c.TransferFee>=5000000{return c,invalid("PAYOUT_TRANSFER_FEE_CENTAVOS")}
 if e=loadNotifications(&c);e!=nil{return c,e}
 if e=loadFCM(&c);e!=nil{return c,e}
 if e=loadOTP(&c);e!=nil{return c,e}
	return c, nil
}

func loadNotifications(c *Config) error {
 for _,p:=range []struct{name string;dst *string}{{"MYSMS_BASE_URL",&c.MySMSBaseURL},{"MYSMS_API_KEY",&c.MySMSAPIKey},{"MYSMS_WEBHOOK_SECRET",&c.MySMSWebhookSecret},{"GMAIL_USER",&c.GmailUser},{"GMAIL_APP_PASSWORD",&c.GmailAppPassword}} {
  v,e:=required(p.name);if e!=nil{return e};*p.dst=v
 }
 u,e:=url.Parse(c.MySMSBaseURL);if e!=nil||u.Hostname()==""||u.User!=nil||u.RawQuery!=""||u.Fragment!=""||u.Path!=""||(u.Scheme!="https"&&(c.Environment=="production"||u.Scheme!="http")){return invalid("MYSMS_BASE_URL")}
 if len(c.MySMSWebhookSecret)<20{return invalid("MYSMS_WEBHOOK_SECRET")}
 c.MySMSDeviceID=strings.TrimSpace(os.Getenv("MYSMS_DEVICE_ID"));if len(c.MySMSDeviceID)>128{return invalid("MYSMS_DEVICE_ID")}
 if v:=strings.TrimSpace(os.Getenv("MYSMS_SIM_SLOT"));v!=""{slot,e:=strconv.Atoi(v);if e!=nil||slot<0||slot>255{return invalid("MYSMS_SIM_SLOT")};c.MySMSSIMSlot=&slot}
 c.GmailUser=strings.TrimSpace(c.GmailUser)
 address,e:=mail.ParseAddress(c.GmailUser);if e!=nil||address.Address!=c.GmailUser||strings.ContainsAny(c.GmailUser,"\r\n"){return invalid("GMAIL_USER")}
 c.GmailAppPassword=strings.Map(func(r rune)rune{if unicode.IsSpace(r){return -1};return r},c.GmailAppPassword)
 if len([]rune(c.GmailAppPassword))!=16{return invalid("GMAIL_APP_PASSWORD")}
 return nil
}

func loadFCM(c *Config)error{
 project,e:=required("FCM_PROJECT_ID");if e!=nil{return e};c.FCMProjectID=strings.TrimSpace(project)
 value,e:=required("FCM_SERVICE_ACCOUNT_JSON");if e!=nil{return e};value=strings.TrimSpace(value)
 raw:=[]byte(value);if !strings.HasPrefix(value,"{"){raw,e=base64.StdEncoding.DecodeString(value);if e!=nil{return invalid("FCM_SERVICE_ACCOUNT_JSON")}}
 var account struct{Type string `json:"type"`;ProjectID string `json:"project_id"`;ClientEmail string `json:"client_email"`;PrivateKey string `json:"private_key"`}
 if json.Unmarshal(raw,&account)!=nil||account.Type!="service_account"||account.ProjectID!=c.FCMProjectID||strings.TrimSpace(account.ClientEmail)==""{return invalid("FCM_SERVICE_ACCOUNT_JSON")}
 c.FCMPrivateKey,e=jwt.ParseRSAPrivateKeyFromPEM([]byte(account.PrivateKey));if e!=nil||c.FCMPrivateKey.Validate()!=nil{return invalid("FCM_SERVICE_ACCOUNT_JSON")};c.FCMClientEmail=strings.TrimSpace(account.ClientEmail);return nil
}

func loadOTP(c *Config)error{
 v,e:=required("OTP_HMAC_KEY");if e!=nil{return e};c.OTPKey,e=base64.StdEncoding.DecodeString(v);if e!=nil||len(c.OTPKey)!=32||string(c.OTPKey)==string(c.DataKey)||string(c.OTPKey)==string(c.LookupKey){return invalid("OTP_HMAC_KEY (must be an independent 32-byte key)")}
 v,e=required("OTP_TTL");if e!=nil{return e};c.OTPTTL,e=time.ParseDuration(v);if e!=nil||c.OTPTTL<time.Minute||c.OTPTTL>5*time.Minute{return invalid("OTP_TTL")};return nil
}
