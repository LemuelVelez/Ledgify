package ledger

import (
 "context"
 "github.com/jackc/pgx/v5"
)

// For online payments fee is the total provider deduction, including any tax
// or foreign fee reflected in the authoritative net amount. Cash stays outside
// the wallet; only the optional commission liability affects payout balances.
func recordCommission(ctx context.Context,tx pgx.Tx,institution,payment string,gross,fee,net int64,bps int,cash bool)error{
 if !ValidAmount(gross)||fee<0||net<0||fee!=gross-net||bps<0||bps>10000{return Bad("Invalid commission accounting")}
 commission:=(gross*int64(bps)+5000)/10000;school:=net-commission
 if _,e:=tx.Exec(ctx,`INSERT INTO commissions(payment_id,rate_bps,gross_centavos,provider_fee_centavos,net_centavos,commission_centavos,school_share_centavos) VALUES($1,$2,$3,$4,$5,$6,$7)`,payment,bps,gross,fee,net,commission,school);e!=nil{return e}
 add:=func(beneficiary,kind string,amount int64)error{if amount==0{return nil};_,e:=tx.Exec(ctx,`INSERT INTO payout_ledger(institution_id,beneficiary,entry_type,amount_centavos,payment_id) VALUES($1,$2,$3,$4,$5)`,institution,beneficiary,kind,amount,payment);return e}
 if e:=add("platform","credit",commission);e!=nil{return e}
 if cash{return add("school","adjustment",-commission)}
 kind:="credit";if school<0{kind="adjustment"};return add("school",kind,school)
}
