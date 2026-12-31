import * as Crypto from "expo-crypto";
import type { SelectOption } from "@/components/ledger/DropdownField";
import type { Payment, PaymentStatus, Period, Fee, User, Balance } from "@/types/ledger";
export const createId=()=>Crypto.randomUUID();
export function formatCurrency(centavos:number){if(!Number.isSafeInteger(centavos))return "—";const sign=centavos<0?"-":"";const n=Math.abs(centavos);return `${sign}₱${Math.floor(n/100).toLocaleString("en-PH")}.${String(n%100).padStart(2,"0")}`;}
export function pesoInput(centavos:number){return `${Math.trunc(centavos/100)}.${String(Math.abs(centavos)%100).padStart(2,"0")}`;}
export function parsePesos(raw:string){const m=/^(\d+)(?:\.(\d{1,2}))?$/.exec(raw.trim());if(!m)throw new Error("Enter pesos with at most two decimal places.");const n=Number(m[1])*100+Number((m[2]??"").padEnd(2,"0"));if(!Number.isSafeInteger(n)||n<=0)throw new Error("Enter a valid positive amount.");return n;}
export function getLabel(options:SelectOption[],value:string){return options.find(x=>x.value===value)?.label??value;}
export function getCollectionTotal(payments:Payment[],status:PaymentStatus="posted"){return payments.filter(p=>p.status===status).reduce((n,p)=>n+p.amountCentavos,0);}
export const getPaymentStatusCount=(payments:Payment[],status:PaymentStatus)=>payments.filter(p=>p.status===status).length;
export function manilaPeriod():Period {const now=new Date(Date.now()+8*3600000);return {periodYear:now.getUTCFullYear(),periodMonth:now.getUTCMonth()+1};}
export function periodLabel(p:Period){return `${String(p.periodMonth).padStart(2,"0")}/${p.periodYear}`;}
export function localBalances(fees:Fee[],users:User[],payments:Payment[],period:Period):Balance[]{
  const pairs=new Map<string,{payerId:string;feeId:string;posted:number}>();
  for(const u of users)if(u.role==="payer"&&u.status==="active")for(const f of fees)if(f.status==="active"&&(f.program==="All Levels"||f.program===u.program))pairs.set(`${u.id}:${f.id}`,{payerId:u.id,feeId:f.id,posted:0});
  for(const p of payments)if(p.status==="posted"&&p.periodYear===period.periodYear&&p.periodMonth===period.periodMonth){const k=`${p.payerId}:${p.feeId}`;const v=pairs.get(k)??{payerId:p.payerId,feeId:p.feeId,posted:0};v.posted+=p.amountCentavos;pairs.set(k,v);}
  const result:Balance[]=[];for(const v of pairs.values()){const f=fees.find(x=>x.id===v.feeId);if(!f)continue;const u=users.find(x=>x.id===v.payerId);const balance=f.amountCentavos-v.posted;result.push({...period,payerId:v.payerId,payerName:u?.name??payments.find(p=>p.payerId===v.payerId)?.payerName??"Former member",feeId:f.id,feeName:f.name,dueDay:f.dueDay,amountCentavos:f.amountCentavos,postedCentavos:v.posted,balanceCentavos:balance,status:balance<=0?"paid":v.posted>0?"partial":"unpaid",overpaid:balance<0});}return result;
}
