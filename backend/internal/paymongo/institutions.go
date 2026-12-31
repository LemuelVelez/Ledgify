package paymongo

import (
 "context"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "regexp"
 "sort"
 "strings"
 "sync"
 "time"

 "golang.org/x/net/html"
)

// The transfers API documents provider_code but does not publish a reliable
// display/type schema. Match its live codes against PayMongo's own public
// directory instead of assuming undocumented API fields or embedding BICs.
const institutionDirectoryURL = "https://docs.paymongo.com/docs/account-settings-available-banks"
const directoryTTL = 15 * time.Minute

var directoryClient = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
 if len(via) >= 3 || req.URL.Scheme != "https" || req.URL.Host != "docs.paymongo.com" { return http.ErrUseLastResponse }
 return nil
}}
var receivingCode = regexp.MustCompile(`^[A-Z0-9]{8}([A-Z0-9]{3})?$`)
var mobileLocal = regexp.MustCompile(`^09[0-9]{9}$`)
var mobileInternational = regexp.MustCompile(`^\+?639[0-9]{9}$`)
var accountDigits = regexp.MustCompile(`^[0-9]{4,34}$`)
var mayaSavings = regexp.MustCompile(`^[0-9]{12}$`)

// Institution is Ledgify's own API representation, not a PayMongo resource.
type Institution struct {
 BIC string `json:"bic"`
 Name string `json:"name"`
 Type string `json:"type"`
 Rails []string `json:"rails"`
 AccountFormat string `json:"accountFormat"`
 Selectable bool `json:"selectable"`
}
type directoryEntry struct { name string; kind string; format string }
var directoryCache struct { sync.Mutex; until time.Time; entries map[string]directoryEntry }

func normalizedName(name string) string {
 return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
  if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' { return r }
  return ' '
 }, strings.ToLower(name))), " ")
}

// GCash and Maya publish their own recipient instructions. Maya Wallet and
// Maya Bank are separate institutions, not interchangeable account formats.
// https://help.gcash.com/hc/en-us/articles/900006927603-How-to-cash-in-through-InstaPay-or-PESONet
// https://www.maya.ph/cashin
// https://support.maya.ph/s/article/Is-my-Maya-number-different-from-my-Maya-Savings-account-number
func classify(name string) directoryEntry {
 n := normalizedName(name)
 switch {
 case strings.Contains(n, "g xchange") || strings.Contains(n, "gcash"):
  return directoryEntry{"GCash ("+name+")", "ewallet", "ph_mobile_local"}
 case strings.HasPrefix(n, "maya bank"):
  return directoryEntry{name, "bank", "maya_bank_12"}
 case strings.HasPrefix(n, "maya philippines") || strings.HasPrefix(n, "paymaya philippines"):
  return directoryEntry{"Maya Wallet ("+name+")", "ewallet", "ph_mobile_local"}
 case strings.Contains(n, "shopeepay"), strings.Contains(n, "gpay network"), strings.Contains(n, "palawanpay"), strings.Contains(n, "dcpay"), strings.Contains(n, "starpay"), strings.Contains(n, "tagcash"), strings.Contains(n, "tayocash"):
  // Do not enable withdrawals when a recipient's format is not established.
  return directoryEntry{name, "ewallet", "unsupported"}
 case strings.Contains(" "+n+" ", " bank "), strings.Contains(" "+n+" ", " banking "), strings.Contains(" "+n+" ", " bankcorp "), strings.HasPrefix(n, "maybank "), strings.HasPrefix(n, "netbank "), strings.HasPrefix(n, "unobank "), strings.HasPrefix(n, "allbank "):
  return directoryEntry{name, "bank", "bank_digits"}
 default:
  return directoryEntry{name, "unknown", "unsupported"}
 }
}

func textContent(n *html.Node) string {
 var parts []string
 var visit func(*html.Node)
 visit = func(v *html.Node) {
  if v.Type == html.TextNode { parts = append(parts, v.Data) }
  if v.Type == html.ElementNode && v.Data == "br" { parts = append(parts, " ") }
  for c:=v.FirstChild;c!=nil;c=c.NextSibling { visit(c) }
 }
 visit(n)
 return strings.Join(strings.Fields(strings.Join(parts," "))," ")
}

func parseDirectory(r io.Reader) (map[string]directoryEntry,error) {
 doc,err:=html.Parse(r);if err!=nil{return nil,err}
 out:=map[string]directoryEntry{}
 ambiguous:=map[string]bool{}
 var walk func(*html.Node)
 walk=func(n *html.Node){
  if n.Type==html.ElementNode&&n.Data=="tr" {
   var cells []string
   for c:=n.FirstChild;c!=nil;c=c.NextSibling {if c.Type==html.ElementNode&&(c.Data=="td"||c.Data=="th"){cells=append(cells,textContent(c))}}
   if len(cells)==3 {
    name:=cells[0];bic:=strings.ToUpper(cells[1]);rail:=strings.ToLower(cells[2])
    if name!=""&&len(name)<=200&&receivingCode.MatchString(bic)&&(rail=="instapay"||rail=="pesonet") {
     key:=rail+":"+bic;entry:=classify(name)
     if prev,ok:=out[key];ok&&(normalizedName(prev.name)!=normalizedName(entry.name)||prev.kind!=entry.kind||prev.format!=entry.format){ambiguous[key]=true}
     out[key]=entry
    }
   }
  }
  for c:=n.FirstChild;c!=nil;c=c.NextSibling {walk(c)}
 }
 walk(doc)
 for key:=range ambiguous {delete(out,key)}
 if len(out)==0{return nil,errors.New("PayMongo institution directory has no usable rows")}
 return out,nil
}

func directory(ctx context.Context)(map[string]directoryEntry,error){
 directoryCache.Lock();defer directoryCache.Unlock()
 if directoryCache.entries!=nil&&time.Now().Before(directoryCache.until){return directoryCache.entries,nil}
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,institutionDirectoryURL,nil);if err!=nil{return nil,err}
 req.Header.Set("Accept","text/html")
 // No API credentials, customer data or account numbers leave for this public directory.
 res,err:=directoryClient.Do(req);if err!=nil{return nil,errors.New("PayMongo institution directory unavailable")};defer res.Body.Close()
 if res.StatusCode!=http.StatusOK{return nil,errors.New("PayMongo institution directory unavailable")}
 const limit=8<<20
 raw,err:=io.ReadAll(io.LimitReader(res.Body,limit+1));if err!=nil||len(raw)>limit{return nil,errors.New("PayMongo institution directory unreadable")}
 entries,err:=parseDirectory(strings.NewReader(string(raw)));if err!=nil{return nil,err}
 directoryCache.entries=entries;directoryCache.until=time.Now().Add(directoryTTL)
 return entries,nil
}

// AvailableInstitutions derives eligibility only from the authenticated live
// rail lists; the directory merely adds human-readable metadata.
func(c Client) AvailableInstitutions(ctx context.Context)([]Institution,error){
 entries,err:=directory(ctx);if err!=nil{return nil,err}
 byCode:=map[string]Institution{}
 for _,rail:=range []string{"instapay","pesonet"}{
  rows,err:=c.Institutions(ctx,rail);if err!=nil{return nil,err}
  for _,row:=range rows{
   var v struct{Code string `json:"provider_code"`}
   if json.Unmarshal(row,&v)!=nil||!receivingCode.MatchString(v.Code){continue}
   prev,exists:=byCode[v.Code]
   if exists&&len(prev.Rails)>0&&prev.Rails[len(prev.Rails)-1]==rail{continue}
   entry,known:=entries[rail+":"+v.Code]
   // The primary branch's eight-character BIC and its XXX suffix are
   // equivalent for directory lookup only; never change the live code.
   if !known&&len(v.Code)==8{entry,known=entries[rail+":"+v.Code+"XXX"]}
   if !known&&len(v.Code)==11&&strings.HasSuffix(v.Code,"XXX"){entry,known=entries[rail+":"+v.Code[:8]]}
   if !exists{prev=Institution{BIC:v.Code,Name:v.Code,Type:"unknown",AccountFormat:"unsupported",Rails:[]string{}}}
   if known{
    if prev.Type=="unknown"&&prev.Name==v.Code{prev.Name=entry.name;prev.Type=entry.kind;prev.AccountFormat=entry.format;prev.Selectable=entry.format!="unsupported"}else if prev.Type!=entry.kind||prev.AccountFormat!=entry.format{prev.Type="unknown";prev.AccountFormat="unsupported";prev.Selectable=false}
   }
   prev.Rails=append(prev.Rails,rail);byCode[v.Code]=prev
  }
 }
 out:=make([]Institution,0,len(byCode));for _,v:=range byCode{out=append(out,v)}
 sort.Slice(out,func(i,j int)bool{if out[i].Type!=out[j].Type{return out[i].Type<out[j].Type};if out[i].Name!=out[j].Name{return out[i].Name<out[j].Name};return out[i].BIC<out[j].BIC})
 return out,nil
}

// NormalizeAccountNumber never converts bank identifiers to numbers; leading
// zeroes are significant. Supported wallet numbers are canonicalized to 09.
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
