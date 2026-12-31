import * as Crypto from "expo-crypto";
import { readState, writeState } from "@/lib/db/database";
import { allows, type Permission } from "@/constants/permissions";
import type { Identity, Fee, User, Payment, FeeInput, MemberInput, CashInput, ReminderInput, Dashboard } from "@/types/ledger";
import { emptyState, type Operation, type StoreState, type Entity, type RecordValue, type PullResponse, type Result, type QueuedOperation } from "./types";

const scopeOf = ({id,institutionId,role,program}: Identity) => ({id,institutionId,role,program});
export function sameOwner(s: StoreState, user: Identity) { return s.scope?.id === user.id && s.scope.institutionId === user.institutionId; }
export function sameScope(s: StoreState, user: Identity) { return sameOwner(s,user) && s.scope?.role === user.role && s.scope.program === user.program; }
export function countPending(s: StoreState) { return s.outbox.length + s.conflicts.length; }
function resetRecords(s: StoreState) { s.cursor="0";s.fees=[];s.users=[];s.payments=[];delete s.dashboard; }
function requireScope(s: StoreState, user: Identity) { if (!sameScope(s,user)) throw new Error("Local account scope changed. Sign in again."); }
export async function bindUser(user: Identity) {
  await writeState(s => {
    if (!sameOwner(s,user)) {
      if (countPending(s)) throw new Error("Another account has unsynced records. Sign in as that account to synchronize or explicitly discard them first.");
      Object.assign(s, emptyState()); delete s.dashboard;
    } else if (!sameScope(s,user)) resetRecords(s);
    s.scope=scopeOf(user);
    if (!s.deviceId) s.deviceId=Crypto.randomUUID().replace(/-/g,"").slice(0,12).toUpperCase();
  });
}
export const clearLocal = () => writeState(s => { Object.assign(s,emptyState());delete s.dashboard; });
export const restartPull = (user: Identity) => writeState(s => {requireScope(s,user);resetRecords(s);});
function replace<T extends {id:string;version:number}>(list:T[], next:T):T[] {const old=list.find(r=>r.id===next.id);if(old&&old.version>next.version)return list;return [...list.filter(r=>r.id!==next.id),next];}
function upsert(s:StoreState,entity:Entity,r:RecordValue) {if(entity==="fee")s.fees=replace(s.fees,r as Fee);else if(entity==="member")s.users=replace(s.users,r as User);else s.payments=replace(s.payments,r as Payment);}
function remove(s:StoreState,entity:Entity,id:string) {if(entity==="fee")s.fees=s.fees.filter(x=>x.id!==id);else if(entity==="member")s.users=s.users.filter(x=>x.id!==id);else s.payments=s.payments.filter(x=>x.id!==id);}
function record(s:StoreState,entity:Entity,id:string):RecordValue|undefined {return (entity==="fee"?s.fees:entity==="member"?s.users:s.payments).find(r=>r.id===id);}
function permission(op:Operation):Permission {return op.entity==="fee"?"fees.write":op.entity==="member"?"members.write":op.entity==="payment"?"payments.cash":"sms.send";}
function allowed(user:Identity,p:Permission) {if(user.status!=="active"||user.mustChangePassword||!allows(user.role,p))throw new Error("Permission denied.");}
function add(s:StoreState,user:Identity,op:Operation,optimistic?:RecordValue) {
  requireScope(s,user);allowed(user,permission(op));
  if (op.entity!=="reminder" && (s.outbox.some(x=>x.operation.entity===op.entity&&x.operation.entityId===op.entityId)||s.conflicts.some(x=>x.operation.entity===op.entity&&x.operation.entityId===op.entityId))) throw new Error("This record has an unsynchronized change. Synchronize or resolve it before editing again.");
  s.outbox.push({operation:op,attempted:false,optimistic});
}
const opBase=(id:string,baseVersion:number)=>({opId:Crypto.randomUUID(),entityId:id,baseVersion,occurredAt:new Date().toISOString()});
const stamp=(version:number)=>({version,updatedAt:new Date().toISOString(),deletedAt:null,pendingSync:true});
export function visible(s:StoreState,user:Identity) {
  if (!sameScope(s,user)) return {fees:[],users:[],payments:[]} as Pick<StoreState,"fees"|"users"|"payments">;
  const next={...s,fees:[...s.fees],users:[...s.users],payments:[...s.payments]};
  for(const q of s.outbox)if(q.optimistic&&allows(user.role,permission(q.operation))&&q.operation.entity!=="reminder")upsert(next,q.operation.entity,q.optimistic);
  return {fees:next.fees,users:next.users,payments:next.payments.sort((a,b)=>b.recordedAt.localeCompare(a.recordedAt))};
}
export function feeInput(f:Fee):FeeInput {const {category,name,program,projectName,amountCentavos,dueDay,status}=f;return {category,name,program,projectName,amountCentavos,dueDay,status};}
export function memberInput(u:User,password?:string):MemberInput {const {name,email,role,program,yearLevel,status,phone,smsOptIn}=u;return {name,email,role,program,yearLevel,status,phone,smsOptIn,...(password?{temporaryPassword:password}:{})};}
function checkAmount(n:number) {if(!Number.isSafeInteger(n)||n<=0||n>100000000000)throw new Error("Enter a valid positive amount in pesos.");}
export async function queueFee(user:Identity,id:string,input:FeeInput,action:"create"|"update") {
  checkAmount(input.amountCentavos);if(!Number.isInteger(input.dueDay)||input.dueDay<1||input.dueDay>28)throw new Error("Due day must be from 1 to 28.");
  if(!input.name.trim()||!input.projectName.trim())throw new Error("Fee name and ledger group are required.");
  return writeState(s=>{const prev=s.fees.find(r=>r.id===id);if(action==="update"&&!prev)throw new Error("Fee not found.");if(action==="create"&&prev)throw new Error("Fee already exists.");const base=prev?.version??0;const optimistic:Fee={...input,id,institutionId:user.institutionId,...stamp(base+1)};add(s,user,{...opBase(id,base),entity:"fee",action,payload:input},optimistic);});
}
export async function queueMember(user:Identity,id:string,input:MemberInput,action:"create"|"update") {
  if(!input.name.trim()||!input.email.includes("@"))throw new Error("A name and email are required.");
  if(action==="create"&&(!input.temporaryPassword||input.temporaryPassword.length<12))throw new Error("Temporary password must contain at least 12 characters.");
  if(action==="update"&&input.temporaryPassword)throw new Error("Temporary passwords are only for new accounts.");
  if(id===user.id)throw new Error("Your own administrator account cannot be edited offline.");
  return writeState(s=>{const prev=s.users.find(r=>r.id===id);if(action==="update"&&!prev)throw new Error("Member not found.");if(action==="create"&&prev)throw new Error("Member already exists.");const base=prev?.version??0;const {temporaryPassword,...fields}=input;const optimistic:User={...fields,id,institutionId:user.institutionId,mustChangePassword:prev?.mustChangePassword??true,...stamp(base+1)};add(s,user,{...opBase(id,base),entity:"member",action,payload:input},optimistic);});
}
export async function queueDeactivate(user:Identity,entity:"fee"|"member",id:string) {
  if(entity==="member"&&id===user.id)throw new Error("Your own account cannot be deactivated.");
  return writeState(s=>{const prev=record(s,entity,id) as Fee|User|undefined;if(!prev)throw new Error("Record not found.");add(s,user,{...opBase(id,prev.version),entity,action:"deactivate",payload:{}},{...prev,status:"inactive",...stamp(prev.version+1)});});
}
export async function queueCash(user:Identity,id:string,input:CashInput) {
  checkAmount(input.amountCentavos);if(!Number.isInteger(input.periodYear)||input.periodYear<1900||input.periodYear>9999||!Number.isInteger(input.periodMonth)||input.periodMonth<1||input.periodMonth>12)throw new Error("Invalid payment period.");
  return writeState(s=>{const payer=s.users.find(r=>r.id===input.payerId&&r.role==="payer"&&r.status==="active");const fee=s.fees.find(r=>r.id===input.feeId&&r.status==="active");if(!payer||!fee||(fee.program!=="All Levels"&&fee.program!==payer.program))throw new Error("Choose a synchronized, applicable payer and fee.");if(s.payments.some(r=>r.id===id))throw new Error("Payment already exists.");const op=opBase(id,0);s.sequence++;const optimistic:Payment={...input,id,payerName:payer.name,feeName:fee.name,method:"cash",status:"posted",collectedById:user.id,referenceNo:`OFF-${s.deviceId}-${s.sequence}`,clientOpId:op.opId,recordedAt:op.occurredAt,voidReason:null,...stamp(1)};add(s,user,{...op,entity:"payment",action:"create",payload:input},optimistic);});
}
export async function queueReminder(user:Identity,input:ReminderInput) {return writeState(s=>add(s,user,{...opBase(Crypto.randomUUID(),0),entity:"reminder",action:"create",payload:input}));}
export async function takeBatch(user:Identity) {return writeState(s=>{requireScope(s,user);const batch=s.outbox.slice(0,50);for(const q of batch)q.attempted=true;return batch.map(q=>q.operation);});}
export async function applyResults(user:Identity,operations:Operation[],results:Result[]) {
  if(results.length!==operations.length||results.some((r,i)=>r.opId!==operations[i].opId||r.entity!==operations[i].entity||r.entityId!==operations[i].entityId||!["applied","conflict","rejected"].includes(r.status)))throw new Error("Invalid synchronization response. Operations remain queued.");
  await writeState(s=>{requireScope(s,user);for(const result of results){const q=s.outbox.find(x=>x.operation.opId===result.opId);if(!q)continue;const op=q.operation;
    if(result.status==="applied"&&op.entity!=="reminder"){if(!result.record||!("id" in result.record)||result.record.id!==op.entityId)throw new Error("Missing synchronized record.");if(allows(user.role,permission(op)))upsert(s,op.entity,result.record);}
    if(result.status!=="applied"){if(result.server&&op.entity!=="reminder"&&allows(user.role,permission(op)))upsert(s,op.entity,result.server);s.conflicts.push({operation:op,result,optimistic:q.optimistic});}
    s.outbox=s.outbox.filter(x=>x.operation.opId!==op.opId);
  }});
}
export async function applyPull(user:Identity,expectedCursor:string,pull:PullResponse) {
  if(!/^\d+$/.test(pull.cursor)||!Array.isArray(pull.changes)||typeof pull.hasMore!=="boolean"||(pull.hasMore&&pull.cursor===expectedCursor))throw new Error("Invalid synchronization cursor.");
  await writeState(s=>{requireScope(s,user);if(s.cursor!==expectedCursor)throw new Error("Synchronization cursor changed.");for(const c of pull.changes){if(c.action==="delete")remove(s,c.entity,c.entityId);else if(c.action==="upsert"&&c.payload?.id===c.entityId)upsert(s,c.entity,c.payload);else throw new Error("Invalid change record.");}if(pull.feeSnapshot!==undefined)s.fees=pull.feeSnapshot;s.cursor=pull.cursor;});
}
export async function saveDashboard(user:Identity,dashboard:Dashboard){return writeState(s=>{requireScope(s,user);s.dashboard=dashboard;});}
export async function savePayment(user:Identity,payment:Payment){return writeState(s=>{requireScope(s,user);upsert(s,"payment",payment);});}
export async function resolve(user:Identity,opId:string,choice:"mine"|"server") {
  return writeState(s=>{requireScope(s,user);const conflict=s.conflicts.find(c=>c.operation.opId===opId);if(!conflict)throw new Error("Conflict not found.");const old=conflict.operation;
    if(choice==="server"){s.conflicts=s.conflicts.filter(c=>c!==conflict);return;}
    allowed(user,permission(old));if(conflict.result.status!=="conflict"||old.entity==="payment"||old.entity==="reminder"||!conflict.result.server)throw new Error("This operation was rejected. Review the reason, dismiss it and make a corrected record.");
    const latest=record(s,old.entity,old.entityId);if(!latest)throw new Error("Server record is no longer available.");
    const op={...old,...opBase(old.entityId,latest.version)} as Operation;
    const optimistic=conflict.optimistic?{...conflict.optimistic,...stamp(latest.version+1)}:undefined;
    s.conflicts=s.conflicts.filter(c=>c!==conflict);add(s,user,op,optimistic);
  });
}
export {readState};
