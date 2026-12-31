package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"ledgify/backend/internal/auth"
	"ledgify/backend/internal/rbac"
	"github.com/go-chi/chi/v5"
)

type identity struct { User auth.User; Session string }
type identityKey struct{}

func respond(w http.ResponseWriter,status int,v any) {
	w.Header().Set("Content-Type","application/json; charset=utf-8")
	w.WriteHeader(status);_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter,status int,code,message string) {
	respond(w,status,map[string]any{"error":map[string]any{"code":code,"message":message,"fields":map[string]string{}}})
}
func decode(w http.ResponseWriter,r *http.Request,v any)bool {
	d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,65536));d.DisallowUnknownFields()
	if d.Decode(v)!=nil||d.Decode(new(any))!=io.EOF{fail(w,400,"invalid_body","Invalid JSON body");return false};return true
}
func authError(w http.ResponseWriter,e error) {
	switch {case errors.Is(e,auth.ErrCredentials):fail(w,401,"invalid_credentials","Invalid credentials or session")
	case errors.Is(e,auth.ErrPassword):fail(w,400,"invalid_password",e.Error())
	default:fail(w,500,"internal","Request could not be completed")}
}
func Require(permission string)func(http.Handler)http.Handler {
	return func(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		i,ok:=r.Context().Value(identityKey{}).(identity)
		if !ok{fail(w,401,"unauthenticated","Sign in required");return}
		if i.User.MustChangePassword{fail(w,403,"password_change_required","Change your temporary password first");return}
		if !rbac.Allows(i.User.Role,permission){fail(w,403,"forbidden","Permission denied");return}
		next.ServeHTTP(w,r)
	})}
}
func requestIP(r *http.Request, trusted []*net.IPNet) string {
 host, _, err := net.SplitHostPort(r.RemoteAddr)
 if err != nil { host = r.RemoteAddr }
 peer := net.ParseIP(host)
 if peer == nil { return host }
 isTrusted := func(ip net.IP) bool {
  for _, network := range trusted { if network.Contains(ip) { return true } }
  return false
 }
 // Never accept a client-supplied X-Forwarded-For from a direct or unknown peer.
 if !isTrusted(peer) { return peer.String() }
 header := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
 if header == "" || len(header) > 2048 { return peer.String() }
 chain := strings.Split(header, ",")
 if len(chain) > 16 { return peer.String() }
 // Traefik appends the connecting address. Walk right to left, discarding
 // trusted hops; never trust the attacker-controlled leftmost entry blindly.
 for i := len(chain)-1; i >= 0; i-- {
  ip := net.ParseIP(strings.TrimSpace(chain[i]))
  if ip == nil { return peer.String() }
  if !isTrusted(ip) { return ip.String() }
 }
 return peer.String()
}
func limit(w http.ResponseWriter,r *http.Request,s auth.Service,keys ...string)bool {
	allowed,err:=s.AllowAttempt(r.Context(),keys...);if err!=nil{authError(w,err);return false}
	if !allowed{w.Header().Set("Retry-After","60");fail(w,429,"rate_limited","Try again later");return false};return true
}
func security(s auth.Service)func(http.Handler)http.Handler {
	return func(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		w.Header().Set("X-Content-Type-Options","nosniff");w.Header().Set("X-Frame-Options","DENY")
		w.Header().Set("Referrer-Policy","no-referrer");w.Header().Set("Cache-Control","no-store")
		w.Header().Set("Content-Security-Policy","default-src 'none'; frame-ancestors 'none'")
		if s.Config.Environment=="production"{w.Header().Set("Strict-Transport-Security","max-age=31536000")}
		o:=r.Header.Get("Origin")
		if o!="" {
			w.Header().Add("Vary","Origin");allowed:=false
			for _,a:=range s.Config.Origins{if o==a{allowed=true;break}}
			if !allowed{fail(w,403,"origin_denied","Origin not allowed");return}
			w.Header().Set("Access-Control-Allow-Origin",o)
			w.Header().Set("Access-Control-Allow-Headers","Authorization, Content-Type, Idempotency-Key")
			w.Header().Set("Access-Control-Allow-Methods","GET, POST, PUT, PATCH, DELETE, OPTIONS")
			if r.Method==http.MethodOptions{w.WriteHeader(204);return}
		}
		next.ServeHTTP(w,r)
	})}
}
func authenticate(s auth.Service)func(http.Handler)http.Handler {
	return func(next http.Handler)http.Handler{return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		token,ok:=strings.CutPrefix(r.Header.Get("Authorization"),"Bearer ");if !ok{authError(w,auth.ErrCredentials);return}
		u,id,err:=s.Authenticate(r.Context(),token);if err!=nil{authError(w,err);return}
		next.ServeHTTP(w,r.WithContext(context.WithValue(r.Context(),identityKey{},identity{u,id})))
	})}
}
func Router(s auth.Service)http.Handler {
	r:=chi.NewRouter();r.Use(security(s))
	r.NotFound(func(w http.ResponseWriter,r *http.Request){fail(w,404,"not_found","Resource not found")})
	r.MethodNotAllowed(func(w http.ResponseWriter,r *http.Request){fail(w,405,"method_not_allowed","Method not allowed")})
	r.Get("/healthz",func(w http.ResponseWriter,r *http.Request){if s.DB.Ping(r.Context())!=nil{fail(w,503,"unavailable","Database unavailable");return};respond(w,200,map[string]string{"status":"ok"})})
	r.Route("/v1",func(r chi.Router){
        publicCheckoutRoutes(r,s)
        publicSMSRoutes(r,s)
        publicPayoutRoutes(r,s)
		r.Post("/auth/login",func(w http.ResponseWriter,r *http.Request){
			var b struct{Email string `json:"email"`;Password string `json:"password"`}
			if !decode(w,r,&b){return}
			email:=strings.ToLower(strings.TrimSpace(b.Email))
			if len(email)>254||len(b.Password)>1024{authError(w,auth.ErrCredentials);return}
			if !limit(w,r,s,"login:ip:"+requestIP(r,s.Config.TrustedProxies),"login:email:"+email){return}
			t,err:=s.Login(r.Context(),b.Email,b.Password);if err!=nil{authError(w,err);return};respond(w,200,t)
		})
		r.Post("/auth/refresh",func(w http.ResponseWriter,r *http.Request){
			var b struct{RefreshToken string `json:"refreshToken"`};if !decode(w,r,&b){return}
			t,err:=s.Refresh(r.Context(),b.RefreshToken);if err!=nil{authError(w,err);return};respond(w,200,t)
		})
		r.Group(func(r chi.Router){
			r.Use(authenticate(s))
			ledgerRoutes(r,s)
            syncRoutes(r,s)
            checkoutRoutes(r,s)
            smsRoutes(r,s)
            pushRoutes(r,s)
            otpRoutes(r,s)
            payoutRoutes(r,s)
            privateKeyRoutes(r,s)
			r.Get("/me",func(w http.ResponseWriter,r *http.Request){respond(w,200,r.Context().Value(identityKey{}).(identity).User)})
			r.Post("/auth/logout",func(w http.ResponseWriter,r *http.Request){if err:=s.Logout(r.Context(),r.Context().Value(identityKey{}).(identity).Session);err!=nil{authError(w,err);return};w.WriteHeader(204)})
			r.Post("/auth/change-password",func(w http.ResponseWriter,r *http.Request){
				var b struct{OldPassword string `json:"oldPassword"`;NewPassword string `json:"newPassword"`};if !decode(w,r,&b){return}
				i:=r.Context().Value(identityKey{}).(identity)
				if !limit(w,r,s,"password:ip:"+requestIP(r,s.Config.TrustedProxies),"password:user:"+i.User.ID){return}
				t,err:=s.ChangePassword(r.Context(),i.User,i.Session,b.OldPassword,b.NewPassword);if err!=nil{authError(w,err);return};respond(w,200,t)
			})
		})
	});return r
}
