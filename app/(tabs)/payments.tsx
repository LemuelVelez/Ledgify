import { router } from "expo-router";
import { CrudScreen, type FieldConfig } from "@/components/ledger/CrudScreen";
import { ScreenShell } from "@/components/ledger/ScreenShell";
import { MONTH_OPTIONS, PAYMENT_METHOD_OPTIONS, PAYMENT_STATUS_OPTIONS } from "@/constants/ledger";
import { allows } from "@/constants/permissions";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import type { Payment } from "@/types/ledger";
import { formatCurrency, getLabel, manilaPeriod, periodLabel } from "@/utils/ledger";
export default function PaymentsScreen(){
  const {currentUser,payments,createPayment,voidPayment,feeOptions,payerOptions,syncNow,online}=useLedger();
  const canCash=allows(currentUser.role,"payments.cash");const canVoid=allows(currentUser.role,"payments.void");
  const fields:FieldConfig<Payment>[]=[{key:"payerId",label:"Payer",type:"dropdown",options:payerOptions,required:true},{key:"feeId",label:"Fee",type:"dropdown",options:feeOptions,required:true},{key:"periodYear",label:"Year",type:"integer",required:true},{key:"periodMonth",label:"Month",type:"dropdown",numeric:true,options:MONTH_OPTIONS,required:true},{key:"amountCentavos",label:"Amount (PHP)",type:"money",required:true}];
  const makeInitial=():Payment=>({id:"",payerId:payerOptions[0]?.value??"",payerName:"",feeId:feeOptions[0]?.value??"",feeName:"",...manilaPeriod(),amountCentavos:0,method:"cash",status:"posted",collectedById:currentUser.id,referenceNo:"",clientOpId:"",recordedAt:"",voidReason:null,version:0,updatedAt:"",deletedAt:null});
  return <ScreenShell title="Payments" subtitle="Cash and online payment history" currentRole={currentUser.role}><CrudScreen addLabel="Record cash payment" emptyText="No synchronized payments." readOnlyText="Your payment history is read-only." records={payments} fields={fields} makeInitial={makeInitial} onCreate={p=>createPayment({payerId:p.payerId,feeId:p.feeId,periodYear:p.periodYear,periodMonth:p.periodMonth,amountCentavos:p.amountCentavos},p.id)} onDelete={voidPayment} canCreate={canCash} canUpdate={false} canDelete={canVoid&&online} canDeleteRecord={p=>p.status==="posted"} deleteLabel="Void" requireReason onRefresh={syncNow} onOpen={p=>router.push({pathname:"/payment-receipt",params:{id:p.id}})} renderTitle={p=>p.payerName} renderSubtitle={p=>`${p.feeName} • ${periodLabel(p)}`} renderMeta={p=>`${formatCurrency(p.amountCentavos)} • ${getLabel(PAYMENT_METHOD_OPTIONS,p.method)} • ${getLabel(PAYMENT_STATUS_OPTIONS,p.status)}\n${p.referenceNo}${p.commission?`\nCommission ${formatCurrency(p.commission.commissionCentavos)} • School ${formatCurrency(p.commission.schoolShareCentavos)}`:""}`}/></ScreenShell>;
}
