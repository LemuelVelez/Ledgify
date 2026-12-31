package rbac

type Role string

const (
	Admin Role = "admin"
	Bursar Role = "bursar"
	Payer Role = "payer"
)

var permissions = map[string][]Role{
	"fees.read": {Admin, Bursar, Payer},
	"fees.write": {Admin},
	"payments.read": {Admin, Bursar, Payer},
	"payments.cash": {Admin, Bursar},
	"payments.void": {Admin},
	"balances.read": {Admin, Bursar, Payer},
	"dashboard.read": {Admin, Bursar, Payer},
	"checkout.create": {Payer},
	"members.read": {Admin, Bursar, Payer},
	"members.write": {Admin},
	"commissions.read": {Admin, Bursar},
	"payouts.read": {Admin, Bursar},
	"payouts.write": {Admin, Bursar},
	"payouts.platform.write": {Admin},
	"payouts.school.write": {Bursar},
	"payout_accounts.platform.write": {Admin},
	"payout_accounts.school.submit": {Bursar},
	"payout_accounts.school.approve": {Admin},
	"sms.read": {Admin, Bursar},
	"sms.send": {Admin, Bursar},
	"push.register": {Admin, Bursar, Payer},
	"audit.read": {Admin},
 "sync.pull": {Admin, Bursar, Payer},
 "sync.push": {Admin, Bursar, Payer},
 "keys.self": {Admin, Bursar, Payer},
 "keys.records": {Admin, Bursar, Payer},
 "keys.rotate": {Admin},
}

func Valid(role Role) bool { return role == Admin || role == Bursar || role == Payer }

func Allows(role Role, permission string) bool {
	for _, r := range permissions[permission] { if r == role { return true } }
	return false
}

func PayoutBeneficiary(role Role) (string, bool) {
	switch role { case Admin: return "platform", true; case Bursar: return "school", true; default: return "", false }
}
