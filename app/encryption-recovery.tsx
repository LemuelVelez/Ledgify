import { useCallback, useEffect, useRef, useState } from "react";
import { ActivityIndicator, AppState, Platform, Pressable, ScrollView, StyleSheet, Text, TextInput, View } from "react-native";
import { Redirect, router, useFocusEffect } from "expo-router";
import { SafeAreaView } from "react-native-safe-area-context";
import { DropdownField } from "@/components/ledger/DropdownField";
import { usePalette, type Palette, radius, spacing } from "@/constants/theme";
import { allows } from "@/constants/permissions";
import { emptyPrivateFields, maintainPrivateKeys, PrivateRecords, type KeyState, type PrivateFields, type RecordType } from "@/lib/crypto/private-records";
import { useAuthenticatedLedger, useLedger } from "@/providers/LedgerProvider";
import type { Identity } from "@/types/ledger";

const errorMessage=(e:unknown)=>e instanceof Error?e.message:"Private record request failed.";
const titles:Record<keyof PrivateFields,string>={guardianName:"Guardian name",address:"Address",birthDate:"Birth date (YYYY-MM-DD)",privateNotes:"Private notes",note:"Private payment note"};
function Action({label,onPress,disabled=false,secondary=false}:{label:string;onPress:()=>void;disabled?:boolean;secondary?:boolean}){
  const colors = usePalette(); const styles = makeStyles(colors);
 return <Pressable accessibilityRole="button" accessibilityState={{disabled}} disabled={disabled} onPress={onPress} style={[styles.button,secondary&&styles.secondary,disabled&&styles.disabled]}><Text style={secondary?styles.secondaryText:styles.buttonText}>{label}</Text></Pressable>;
}
function Workspace({user}:{user:Identity}){
  const colors = usePalette(); const styles = makeStyles(colors);
 const {api,online,users,payments,privateKeyMaintenanceError}=useAuthenticatedLedger();
 const [client]=useState(()=>new PrivateRecords(api,user));
 const [keyState,setKeyState]=useState<KeyState|null>(null);
 const [pass,setPass]=useState("");const [confirm,setConfirm]=useState("");const [showBackup,setShowBackup]=useState(false);
 const [kind,setKind]=useState<RecordType>("payer_profile");const [id,setId]=useState(user.role==="payer"?user.id:"");
 const [fields,setFields]=useState<PrivateFields>(emptyPrivateFields);const [version,setVersion]=useState<number|null>(null);const [missing,setMissing]=useState(0);
 const [busy,setBusy]=useState(false);const [error,setError]=useState("");const [notice,setNotice]=useState("");
 const generation=useRef(0);const lock=useRef(false);
 const clearSensitive=useCallback(()=>{generation.current++;setPass("");setConfirm("");setFields(emptyPrivateFields());setVersion(null);setMissing(0);setShowBackup(false);setNotice("");setError("");},[]);
 useFocusEffect(useCallback(()=>()=>clearSensitive(),[clearSensitive]));
 useEffect(()=>{const sub=AppState.addEventListener("change",s=>{if(s!=="active")clearSensitive();});return()=>sub.remove();},[clearSensitive]);
 useEffect(()=>{let alive=true;if(!online){clearSensitive();setKeyState(null);return;}if(Platform.OS==="web")return;
  void client.state().then(s=>{if(alive)setKeyState(s);},e=>{if(alive)setError(errorMessage(e));});return()=>{alive=false;};
 },[client,online,clearSensitive]);
 const execute=async(fn:(current:()=>boolean)=>Promise<void>)=>{
  if(lock.current||!online)return;lock.current=true;setBusy(true);setError("");setNotice("");const token=generation.current;
  const current=()=>generation.current===token;
  try{await fn(current);}catch(e){if(current())setError(errorMessage(e));}finally{lock.current=false;setBusy(false);}
 };
 const updateState=()=>execute(async valid=>{const next=await client.state();if(valid())setKeyState(next);});
 const setup=()=>execute(async valid=>{
  if(keyState!=="recovery_required"&&pass!==confirm)throw new Error("Recovery passphrases do not match.");
  if(keyState==="recovery_required")await client.recover(pass);else await client.enrollOrChangeBackup(pass);
  if(valid()){setPass("");setConfirm("");setShowBackup(false);setKeyState("ready");setNotice("Encryption key is ready on this device.");}
 });
 const selectKind=(value:string)=>{if(busy)return;clearSensitive();setKind(value as RecordType);setId(value==="payer_profile"&&user.role==="payer"?user.id:"");};
 const selectId=(value:string)=>{if(busy)return;clearSensitive();setId(value);};
 const options=kind==="payer_profile"?(user.role==="payer"?[{label:user.name,value:user.id}]:users.filter(u=>u.role==="payer"&&!u.pendingSync).map(u=>({label:u.name,value:u.id}))):payments.filter(p=>!p.pendingSync).map(p=>({label:`${p.referenceNo} · ${p.payerName} · ${p.feeName}`,value:p.id}));
 const formFields: (keyof PrivateFields)[]=kind==="payer_profile"?["guardianName","address","birthDate","privateNotes"]:["note"];
 if(Platform.OS==="web")return <Text style={styles.body}>Private records are available only in the native app, where your private key is protected by SecureStore.</Text>;
 return <>
  <View style={styles.card}><Text style={styles.heading}>Encryption and recovery</Text><Text style={styles.body}>Guardian names, addresses, birth dates and private notes are encrypted on your device. Your account password cannot recover them. Save a separate, strong recovery passphrase somewhere safe. Losing both your device key and recovery passphrase means you cannot recover your private records.</Text><Text style={styles.body}>Fees, payment amounts, phone numbers and payout information are not end-to-end encrypted. Phone and account numbers use server-side encryption at rest.</Text><Text style={styles.status}>{!online?"Internet required":keyState==="ready"?"Device key ready":keyState==="not_enrolled"?"Set up your device key":keyState==="recovery_required"?"Recovery required":"Checking encryption key…"}</Text>
  {online&&keyState===null?<Action label="Check key status" onPress={updateState} disabled={busy}/>:null}
  {online&&keyState==="ready"&&!showBackup?<Action label="Change recovery passphrase" secondary onPress={()=>{setShowBackup(true);setPass("");setConfirm("");}} disabled={busy}/>:null}
  {online&&keyState&&(keyState!=="ready"||showBackup)?<><TextInput accessibilityLabel="Recovery passphrase" style={styles.input} value={pass} onChangeText={setPass} secureTextEntry autoCapitalize="none" autoCorrect={false} autoComplete="off" editable={!busy} placeholder="Recovery passphrase (16+ characters)" placeholderTextColor={colors.muted}/>{keyState!=="recovery_required"?<TextInput accessibilityLabel="Confirm recovery passphrase" style={styles.input} value={confirm} onChangeText={setConfirm} secureTextEntry autoCapitalize="none" autoCorrect={false} autoComplete="off" editable={!busy} placeholder="Confirm recovery passphrase" placeholderTextColor={colors.muted}/>:null}<Action label={keyState==="recovery_required"?"Restore device key":keyState==="ready"?"Save new recovery backup":"Create encryption key"} onPress={setup} disabled={busy||!pass}/>{showBackup?<Action secondary label="Cancel" disabled={busy} onPress={()=>{setPass("");setConfirm("");setShowBackup(false);}}/>:null}</>:null}</View>
  {error?<Text accessibilityRole="alert" style={styles.error}>{error}</Text>:null}{notice?<Text accessibilityRole="alert" style={styles.status}>{notice}</Text>:null}{busy?<ActivityIndicator color={colors.primary}/>:null}
  {keyState==="ready"&&online?<>
   {allows(user.role,"keys.rotate")?<View style={styles.card}><Text style={styles.heading}>Reader access maintenance</Text><Text style={styles.body}>New staff need an enrolled identity key. Re-encrypt existing private records for current readers when membership changes. This runs automatically while an enrolled administrator is online. Removed readers cannot obtain the updated keys; copies they previously downloaded cannot be revoked.</Text>{privateKeyMaintenanceError?<Text style={styles.error}>{privateKeyMaintenanceError}</Text>:null}<Action label="Update reader access now" disabled={busy} onPress={()=>void execute(async valid=>{const result=await maintainPrivateKeys(api,user);if(valid())setNotice(`${result.rotated} records updated. ${result.blocked} require another existing reader or a later retry.`);})}/></View>:null}
   <View style={styles.card}><Text style={styles.heading}>Private records</Text><Text style={styles.body}>Private record editing needs internet. Unsynchronized members and payments must sync first. Plaintext is not placed in the offline ledger or outbox.</Text><DropdownField label="Record type" value={kind} options={[{label:"Payer private profile",value:"payer_profile"},{label:"Payment note",value:"payment_note"}]} onChange={selectKind}/><DropdownField label="Record" value={id} options={options} onChange={selectId}/><Action label="Open private record" disabled={busy||!id} onPress={()=>void execute(async valid=>{setVersion(null);setFields(emptyPrivateFields());const result=await client.read(kind,id);if(valid()){setFields(result.fields);setVersion(result.version);setMissing(result.missing);}})}/>
    {version!==null?<>{missing>0?<Text style={styles.error}>{missing} eligible reader(s) have not enrolled their encryption keys. They cannot read this record until enrollment and reader access maintenance are complete.</Text>:null}{formFields.map(field=><View key={field} style={styles.field}><Text style={styles.label}>{titles[field]}</Text><TextInput accessibilityLabel={titles[field]} style={[styles.input,(field==="privateNotes"||field==="note"||field==="address")&&styles.multiline]} value={fields[field]} onChangeText={text=>setFields(old=>({...old,[field]:text}))} editable={!busy} autoComplete="off" autoCorrect={false} multiline={field==="privateNotes"||field==="note"||field==="address"} maxLength={field==="birthDate"?10:field==="guardianName"?250:3000} placeholderTextColor={colors.muted}/></View>)}<Action label="Encrypt and save" disabled={busy} onPress={()=>void execute(async valid=>{const result=await client.save(kind,id,version,fields);if(valid()){setVersion(result.version);setMissing(result.missing);setNotice("Encrypted record saved.");}})}/><Action label="Close private record" secondary disabled={busy} onPress={clearSensitive}/></>:null}</View>
  </>:null}
 </>;
}
export default function EncryptionRecoveryScreen(){
  const colors = usePalette(); const styles = makeStyles(colors);
 const {ready,isAuthenticated,currentUser}=useLedger();
 if(!ready)return <ActivityIndicator style={{flex:1}} color={colors.primary}/>;
 if(!isAuthenticated||!currentUser)return <Redirect href="/auth"/>;
 return <SafeAreaView style={styles.page}><ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={styles.content}><Action label="Back to dashboard" secondary onPress={()=>router.replace("/dashboard")}/><Workspace key={`${currentUser.id}:${currentUser.role}`} user={currentUser}/></ScrollView></SafeAreaView>;
}
const makeStyles = (colors: Palette) => StyleSheet.create({page:{flex:1,backgroundColor:colors.background},content:{width:"100%",maxWidth:800,alignSelf:"center",gap:spacing.md,padding:spacing.lg,paddingBottom:spacing.xl},card:{backgroundColor:colors.card,borderColor:colors.border,borderWidth:1,borderRadius:radius.lg,padding:spacing.md,gap:spacing.md},heading:{fontSize:20,fontWeight:"600",color:colors.text},body:{fontSize:14,lineHeight:21,color:colors.text},status:{fontSize:14,fontWeight:"600",color:colors.success},error:{fontSize:14,color:colors.danger},input:{minHeight:48,borderWidth:1,borderColor:colors.border,borderRadius:radius.md,padding:spacing.sm,color:colors.text,backgroundColor:colors.background,fontSize:15},multiline:{minHeight:90,textAlignVertical:"top"},button:{minHeight:48,borderRadius:radius.md,backgroundColor:colors.primary,alignItems:"center",justifyContent:"center",paddingHorizontal:spacing.md},buttonText:{fontSize:15,fontWeight:"600",color:colors.onPrimary},secondary:{backgroundColor:colors.primarySoft},secondaryText:{fontSize:15,fontWeight:"600",color:colors.primary},disabled:{opacity:.5},field:{gap:spacing.xs},label:{fontSize:14,fontWeight:"600",color:colors.text}});
