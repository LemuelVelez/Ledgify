package rbac

type Role string
const ( Admin Role="admin"; Bursar Role="bursar"; Payer Role="payer" )
var permissions=map[string][]Role{
 "fees.read":{Admin,Bursar,Payer},"fees.write":{Admin},"payments.read":{Admin,Bursar,Payer},"payments.cash":{Admin,Bursar},"payments.void":{Admin},"checkout.create":{Payer},"members.read":{Admin,Bursar,Payer},"members.write":{Admin},"payouts.read":{Admin,Bursar},"payouts.write":{Admin},"sms.read":{Admin,Bursar},"sms.send":{Admin,Bursar},"audit.read":{Admin},
}
func Allows(role Role, permission string)bool{for _,r:=range permissions[permission]{if r==role{return true}};return false}
