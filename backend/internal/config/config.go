package config

import (
	"encoding/base64"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"ledgify/backend/internal/cryptox"
)

type Config struct {
	Environment, Port, DatabaseURL, JWTSecret, AdminEmail, AdminPassword, AdminPhone string
	PublicAPIURL, AppDeepLink string
	Origins []string
	AccessTTL, RefreshTTL time.Duration
	DataKey, LookupKey []byte
}

func invalid(name string) error { return fmt.Errorf("invalid %s", name) }

func required(name string) (string, error) {
	v := os.Getenv(name)
	if strings.TrimSpace(v) == "" || strings.Contains(v, "CHANGE_ME") { return "", invalid(name) }
	return v, nil
}

func Load() (Config, error) {
	var c Config
	for _, p := range []struct{ name string; dst *string }{
		{"APP_ENV", &c.Environment}, {"PORT", &c.Port}, {"DATABASE_URL", &c.DatabaseURL},
		{"JWT_SECRET", &c.JWTSecret}, {"BOOTSTRAP_ADMIN_EMAIL", &c.AdminEmail},
		{"BOOTSTRAP_ADMIN_PASSWORD", &c.AdminPassword}, {"PUBLIC_API_URL", &c.PublicAPIURL},
		{"APP_DEEP_LINK", &c.AppDeepLink},
	} {
		v, err := required(p.name); if err != nil { return c, err }; *p.dst = v
	}
	if c.Environment != "development" && c.Environment != "production" && c.Environment != "test" { return c, invalid("APP_ENV") }
	port, err := strconv.Atoi(c.Port); if err != nil || port < 1 || port > 65535 { return c, invalid("PORT") }
	if len(c.JWTSecret) < 64 { return c, invalid("JWT_SECRET") }
	if len(c.AdminPassword) < 12 || len(c.AdminPassword) > 1024 { return c, invalid("BOOTSTRAP_ADMIN_PASSWORD") }
	c.AdminEmail = strings.ToLower(strings.TrimSpace(c.AdminEmail))
	address, err := mail.ParseAddress(c.AdminEmail)
	if err != nil || address.Address != c.AdminEmail || len(c.AdminEmail) > 254 { return c, invalid("BOOTSTRAP_ADMIN_EMAIL") }
	c.AdminPhone, err = cryptox.NormalizePhone(os.Getenv("BOOTSTRAP_ADMIN_PHONE")); if err != nil { return c, invalid("BOOTSTRAP_ADMIN_PHONE") }
	u, err := url.Parse(c.DatabaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Path == "" || u.Path == "/" { return c, invalid("DATABASE_URL") }
	if c.Environment == "production" {
		switch u.Query().Get("sslmode") { case "require", "verify-ca", "verify-full": default: return c, invalid("DATABASE_URL sslmode") }
	}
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
	for _, p := range []struct{ name string; dst *[]byte }{{"DATA_ENCRYPTION_KEY", &c.DataKey}, {"LOOKUP_HMAC_KEY", &c.LookupKey}} {
		v, err := required(p.name); if err != nil { return c, err }
		b, err := base64.StdEncoding.DecodeString(v); if err != nil || len(b) != 32 { return c, invalid(p.name) }; *p.dst = b
	}
	origins, err := required("CORS_ALLOWED_ORIGINS"); if err != nil { return c, err }
	for _, origin := range strings.Split(origins, ",") {
		origin = strings.TrimSpace(origin)
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && (c.Environment == "production" || u.Scheme != "http")) { return c, invalid("CORS_ALLOWED_ORIGINS") }
		c.Origins = append(c.Origins, origin)
	}
	return c, nil
}
