import * as Crypto from "expo-crypto";
import { Platform } from "react-native";
import nacl from "tweetnacl";
import { scryptAsync } from "@noble/hashes/scrypt";
import { fromByteArray, toByteArray } from "base64-js";
import { ApiClient, ApiError } from "@/lib/api/client";
import { secureGet, secureSet, secureDelete } from "@/lib/api/secure-storage";
import { allows } from "@/constants/permissions";
import type { Identity } from "@/types/ledger";

// Use the native secure PRNG, never Math.random (including development).
nacl.setPRNG((target, length) => { const random = Crypto.getRandomValues(new Uint8Array(length)); target.set(random); random.fill(0); });
const b64 = fromByteArray;
const bytes = (text: string) => toByteArray(text);
const equal = (a: Uint8Array, b: Uint8Array) => a.length === b.length && nacl.verify(a, b);
const encoder = new TextEncoder();
const decoder = new TextDecoder();
const random = (n: number) => nacl.randomBytes(n);
const kdf = { N: 32768, r: 8, p: 3, dkLen: 32, maxmem: 64 * 1024 * 1024, asyncTick: 10 } as const;
export type RecordType = "payer_profile" | "payment_note";
export type PrivateFields = { guardianName: string; address: string; birthDate: string; privateNotes: string; note: string };
export const emptyPrivateFields = (): PrivateFields => ({guardianName:"",address:"",birthDate:"",privateNotes:"",note:""});
type Backup = { publicKey: string; encryptedBackup: string; backupNonce: string; recoverySalt: string; version: number };
type Recipient = { userId: string; publicKey: string };
type RecipientSet = { payerId: string; readers: Recipient[]; missing: number };
type WrappedKey = { publicKey: string; senderKey: string; nonce: string; ciphertext: string };
type EncryptedRecord = { type: RecordType; id: string; payerId: string; version: number; ciphertext: string; nonce: string; wrappedKey: WrappedKey; updatedAt: string };
type RotationCandidate = { type: RecordType; id: string; cursor: string; canRotate: boolean };
export type KeyState = "not_enrolled" | "recovery_required" | "ready";
const storageKey = (u: Pick<Identity,"institutionId"|"id">) => `ledgify.e2ee.v1.${u.institutionId}.${u.id}`;
export const forgetDeviceKey = (u: Pick<Identity,"institutionId"|"id">) => secureDelete(storageKey(u));
function notFound(e: unknown) { return e instanceof ApiError && e.status === 404; }
function checkPassphrase(passphrase: string) { if(passphrase.length < 16 || encoder.encode(passphrase).length > 1024) throw new Error("Use a separate recovery passphrase of at least 16 characters and at most 1024 UTF-8 bytes."); }
function path(kind: RecordType,id: string){ return `/encrypted-records/${kind}/${encodeURIComponent(id)}`; }
function payload(kind: RecordType,fields: PrivateFields) {
 if(kind === "payment_note") return { note: fields.note };
 if(fields.birthDate && !/^\d{4}-\d{2}-\d{2}$/.test(fields.birthDate)) throw new Error("Use YYYY-MM-DD for birth date.");
 return {guardianName:fields.guardianName,address:fields.address,birthDate:fields.birthDate,privateNotes:fields.privateNotes};
}
function decodeFields(kind: RecordType,value: unknown):PrivateFields {
 if(!value || typeof value!=="object") throw new Error("Invalid private record.");
 const result=emptyPrivateFields(); const fields=kind==="payment_note"?["note"] as const:["guardianName","address","birthDate","privateNotes"] as const;
 for(const key of fields){const v=(value as Record<string,unknown>)[key];if(typeof v!=="string")throw new Error("Invalid private record field.");result[key]=v;}
 return result;
}
export class PrivateRecords {
 constructor(private readonly api: ApiClient,private readonly user: Identity) {}
 private active() {
  if(Platform.OS==="web")throw new Error("Private records and key recovery require the native Ledgify app.");
  const u=this.api.current?.user;if(!u||u.id!==this.user.id||u.institutionId!==this.user.institutionId||u.role!==this.user.role||u.mustChangePassword||u.status!=="active")throw new Error("Session changed. Open private records again.");
 }
 private async call<T>(url:string,method:"GET"|"PUT"="GET",data?:unknown){this.active();const v=await this.api.call<T>(url,method,data);this.active();return v;}
 private async backup(){try{return await this.call<Backup>("/keys/me");}catch(e){if(notFound(e))return null;throw e;}}
 private async local(){this.active();const raw=await secureGet(storageKey(this.user));this.active();if(!raw)return null;const secret=bytes(raw);if(secret.length!==32){secret.fill(0);throw new Error("Invalid local identity key. Restore your recovery backup.");}return secret;}
 async state():Promise<KeyState>{const backup=await this.backup();if(!backup)return "not_enrolled";const secret=await this.local();if(!secret)return "recovery_required";try{return equal(nacl.box.keyPair.fromSecretKey(secret).publicKey,bytes(backup.publicKey))?"ready":"recovery_required";}finally{secret.fill(0);}}
 private async key(){const backup=await this.backup();const secret=await this.local();if(!backup||!secret)throw new Error("Set up or recover your encryption key first.");if(!equal(nacl.box.keyPair.fromSecretKey(secret).publicKey,bytes(backup.publicKey))){secret.fill(0);throw new Error("Restore your recovery backup before opening private records.");}return secret;}
 async enrollOrChangeBackup(passphrase:string){
  checkPassphrase(passphrase);const existing=await this.backup();let secret=await this.local();
  if(existing&&(!secret||!equal(nacl.box.keyPair.fromSecretKey(secret).publicKey,bytes(existing.publicKey)))){secret?.fill(0);throw new Error("Recover the existing identity key first.");}
  if(!secret)secret=nacl.box.keyPair().secretKey;
  let derived:Uint8Array|undefined;
  try{
   const salt=random(32),nonce=random(24),pub=nacl.box.keyPair.fromSecretKey(secret).publicKey;
   derived=await scryptAsync(passphrase,salt,kdf);this.active();
   // Save the identity before uploading so an interrupted enrollment can be retried without generating another identity.
   await secureSet(storageKey(this.user),b64(secret));this.active();
   await this.call<Backup>("/keys/me","PUT",{publicKey:b64(pub),encryptedBackup:b64(nacl.secretbox(secret,nonce,derived)),backupNonce:b64(nonce),recoverySalt:b64(salt),version:existing?.version??0});
  }finally{derived?.fill(0);secret.fill(0);}
 }
 async recover(passphrase:string){
  checkPassphrase(passphrase);const backup=await this.backup();if(!backup)throw new Error("There is no recovery backup for this account.");
  const key=await scryptAsync(passphrase,bytes(backup.recoverySalt),kdf);let secret:Uint8Array|null=null;
  try{secret=nacl.secretbox.open(bytes(backup.encryptedBackup),bytes(backup.backupNonce),key);if(!secret||secret.length!==32||!equal(nacl.box.keyPair.fromSecretKey(secret).publicKey,bytes(backup.publicKey)))throw new Error("Incorrect recovery passphrase or invalid backup.");this.active();await secureSet(storageKey(this.user),b64(secret));this.active();}
  finally{key.fill(0);secret?.fill(0);}
 }
 private recipients(kind:RecordType,id:string){return this.call<RecipientSet>(`/keys/recipients?type=${kind}&id=${encodeURIComponent(id)}`);}
 private decrypt(record:EncryptedRecord,secret:Uint8Array):PrivateFields {
  const wrap=record.wrappedKey;
  if(!equal(nacl.box.keyPair.fromSecretKey(secret).publicKey,bytes(wrap.publicKey)))throw new Error("This record is not wrapped for your key.");
  const key=nacl.box.open(bytes(wrap.ciphertext),bytes(wrap.nonce),bytes(wrap.senderKey),secret);if(!key||key.length!==32)throw new Error("Cannot unlock private record.");
  let plain:Uint8Array|null=null;
  try{plain=nacl.secretbox.open(bytes(record.ciphertext),bytes(record.nonce),key);if(!plain)throw new Error("Private record authentication failed.");const envelope=JSON.parse(decoder.decode(plain));if(envelope.type!==record.type||envelope.id!==record.id||envelope.payerId!==record.payerId||envelope.version!==record.version)throw new Error("Private record context mismatch.");return decodeFields(record.type,envelope.fields);}
  finally{plain?.fill(0);key.fill(0);}
 }
 async read(kind:RecordType,id:string){
  const secret=await this.key();try{
   const recipients=await this.recipients(kind,id);
   let record:EncryptedRecord;try{record=await this.call<EncryptedRecord>(path(kind,id));}catch(e){if(notFound(e))return {fields:emptyPrivateFields(),version:0,missing:recipients.missing};throw e;}
   if(record.id!==id||record.type!==kind||record.payerId!==recipients.payerId)throw new Error("Private record context mismatch.");
   return {fields:this.decrypt(record,secret),version:record.version,missing:recipients.missing};
  }finally{secret.fill(0);}
 }
 async save(kind:RecordType,id:string,version:number,fields:PrivateFields){
  const secret=await this.key();try{
   const recipients=await this.recipients(kind,id);const own=recipients.readers.find(r=>r.userId===this.user.id);if(!own||!equal(bytes(own.publicKey),nacl.box.keyPair.fromSecretKey(secret).publicKey))throw new Error("Your encryption key is not an authorized reader.");
   const plain=encoder.encode(JSON.stringify({type:kind,id,payerId:recipients.payerId,version:version+1,fields:payload(kind,fields)}));
   if(plain.length>16368){plain.fill(0);throw new Error("Private record is too long.");}
   const key=random(32),nonce=random(24),sender=nacl.box.keyPair();
   try{
    const wrappedKeys:Record<string,WrappedKey>={};
    for(const r of recipients.readers){const n=random(24);wrappedKeys[r.userId]={publicKey:r.publicKey,senderKey:b64(sender.publicKey),nonce:b64(n),ciphertext:b64(nacl.box(key,n,bytes(r.publicKey),sender.secretKey))};}
    const record=await this.call<EncryptedRecord>(path(kind,id),"PUT",{version,nonce:b64(nonce),ciphertext:b64(nacl.secretbox(plain,nonce,key)),wrappedKeys});
    return {version:record.version,missing:recipients.missing};
   }finally{plain.fill(0);key.fill(0);sender.secretKey.fill(0);}
  }finally{secret.fill(0);}
 }
 async rotatePending(){
  if(!allows(this.user.role,"keys.rotate"))throw new Error("Only administrators can run access-key maintenance.");
  if(await this.state()!=="ready")throw new Error("Set up or recover your encryption key first.");
  let after="",rotated=0,blocked=0;const limit=50;
  // Process each candidate once per pass; conflicts are retried on a later pass.
  for(;;){const batch=await this.call<RotationCandidate[]>(`/encrypted-records/rotation?after=${encodeURIComponent(after)}`);for(const c of batch){after=c.cursor;if(!c.canRotate){blocked++;continue;}try{const current=await this.read(c.type,c.id);if(!current.version){blocked++;continue;}await this.save(c.type,c.id,current.version,current.fields);rotated++;}catch(e){if(e instanceof ApiError&&(e.status===409||e.status===404)){blocked++;continue;}throw e;}}if(batch.length<limit)break;}
  return {rotated,blocked};
 }
}
// Manual and automatic maintenance use a shared single-flight lock per account.
const runs=new Map<string,Promise<{rotated:number;blocked:number}>>();
export function maintainPrivateKeys(api:ApiClient,user:Identity){const id=storageKey(user);const previous=runs.get(id);if(previous)return previous;const task=new PrivateRecords(api,user).rotatePending();runs.set(id,task);void task.finally(()=>{if(runs.get(id)===task)runs.delete(id);}).catch(()=>undefined);return task;}
