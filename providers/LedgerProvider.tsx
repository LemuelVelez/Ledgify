import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { AppState, Platform } from "react-native";
import * as Network from "expo-network";
import { ApiClient, offlineLimit, type SavedSession } from "@/lib/api/client";
import { forgetDeviceKey, maintainPrivateKeys, PrivateRecords } from "@/lib/crypto/private-records";
import { durable } from "@/lib/db/database";
import * as repo from "@/lib/sync/repository";
import { SyncEngine } from "@/lib/sync/engine";
import { emptyState, type StoreState, type Conflict, type RecordValue } from "@/lib/sync/types";
import type { Fee, User, Payment, Identity, ReminderInput, CashInput } from "@/types/ledger";
import { allows } from "@/constants/permissions";
import { createId, formatCurrency, localBalances, manilaPeriod } from "@/utils/ledger";

export type ConflictView = {opId:string;entity:Conflict["operation"]["entity"];action:Conflict["operation"]["action"];status:Conflict["result"]["status"];message:string;canKeepMine:boolean;mine?:RecordValue;server?:RecordValue};
type SyncStatus = "online" | "offline" | "syncing" | "error";
const message = (e: unknown) => e instanceof Error ? e.message : "Request failed.";
const connected = (n: Network.NetworkState) => n.isConnected === true && n.isInternetReachable !== false;
const isValid = (s: SavedSession | null, now: number) => !!s && s.user.status === "active" && now >= s.lastOnlineAt && now-s.lastOnlineAt <= offlineLimit;
export function LedgerProvider({ children }: { children: ReactNode }) {
  const [session,setSession]=useState<SavedSession|null>(null);
  const [sessionEpoch,setSessionEpoch]=useState(0);
  const [store,setStore]=useState<StoreState>(emptyState);
  const [ready,setReady]=useState(false);
  const [startupError,setStartupError]=useState("");
  const [online,setOnline]=useState(false);
  const networkRef=useRef(false);
  const [syncStatus,setSyncStatus]=useState<SyncStatus>("offline");
  const [syncError,setSyncError]=useState("");
  const [privateKeyMaintenanceError,setPrivateKeyMaintenanceError]=useState("");
  const [now,setNow]=useState(Date.now);
  const [api]=useState(()=>new ApiClient(next=>{setSession(next);setNow(Date.now());}));
  const lifecycle=useRef(false);
  const refreshLocal=useCallback(async()=>{setStore(await repo.readState());},[]);
  const [engine]=useState(()=>new SyncEngine(api,refreshLocal,(status,detail)=>{setSyncStatus(status);setSyncError(detail??"");}));
  const launch=useCallback((force=false)=>{
    if(lifecycle.current||!networkRef.current||!api.current)return;
    void engine.run(force).catch(()=>undefined);
  },[api,engine]);
  useEffect(()=>{
    let mounted=true;
    const updateNetwork=(n:Network.NetworkState)=>{if(!mounted)return;const next=connected(n);networkRef.current=next;setOnline(next);if(next)launch();else setSyncStatus("offline");};
    lifecycle.current=true;
    (async()=>{
      try{
        const local=await repo.readState();if(!mounted)return;setStore(local);
        const saved=await api.restore();if(!mounted)return;
        if(saved&&!repo.sameOwner(local,saved.user))await api.clear();
        if(saved&&repo.sameOwner(local,saved.user)&&!repo.sameScope(local,saved.user)){await repo.bindUser(saved.user);await refreshLocal();}
        const n=await Network.getNetworkStateAsync().catch(()=>({isConnected:false}));if(!mounted)return;
        updateNetwork(n);
        setReady(true);lifecycle.current=false;if(networkRef.current)launch(true);
      }catch(e){if(mounted){setStartupError(message(e));setReady(true);lifecycle.current=false;}}
    })();
    const network=Network.addNetworkStateListener(updateNetwork);
    const app=AppState.addEventListener("change",state=>{if(state==="active"){setNow(Date.now());void Network.getNetworkStateAsync().then(updateNetwork).catch(()=>undefined);launch();}});
    const interval=setInterval(()=>{setNow(Date.now());if(AppState.currentState==="active"||Platform.OS==="web")launch();},60000);
    return()=>{mounted=false;network.remove();app.remove();clearInterval(interval);};
  },[api,engine,launch,refreshLocal]);
  const currentUser=ready&&!startupError&&isValid(session,Date.now())&&(durable||online)?session!.user:null;
  const isAuthenticated=!!currentUser&&!currentUser.mustChangePassword;
  const maintenanceID=currentUser?.id;
  const maintenanceRole=currentUser?.role;
  useEffect(()=>{
    setPrivateKeyMaintenanceError("");
    if(!online||!isAuthenticated||Platform.OS==="web"||!maintenanceID||!maintenanceRole||!allows(maintenanceRole,"keys.rotate"))return;
    let alive=true;let running=false;
    const run=async()=>{
      const u=api.current?.user;
      if(!alive||running||AppState.currentState!=="active"||!u||u.id!==maintenanceID||lifecycle.current)return;
      running=true;
      try{if(await new PrivateRecords(api,u).state()!=="ready")return;const result=await maintainPrivateKeys(api,u);if(alive)setPrivateKeyMaintenanceError(result.blocked?`${result.blocked} private record(s) need another existing reader or a later retry.`:"");}
      catch(e){if(alive)setPrivateKeyMaintenanceError(message(e));}finally{running=false;}
    };
    void run();const timer=setInterval(()=>void run(),60000);const listener=AppState.addEventListener("change",state=>{if(state==="active")void run();});
    return()=>{alive=false;clearInterval(timer);listener.remove();};
  },[api,online,isAuthenticated,maintenanceID,maintenanceRole]);
  const pendingCount=repo.countPending(store);
  const data=useMemo(()=>currentUser&&isAuthenticated?repo.visible(store,currentUser):{users:[],fees:[],payments:[]},[store,currentUser,isAuthenticated]);
  const {users,fees,payments}=data;
  const activeInstitutionId=currentUser?.institutionId??"00000000-0000-4000-8000-000000000001";
  const balances=useMemo(()=>localBalances(fees,users,payments,manilaPeriod()),[fees,users,payments,now]);
  const dashboard=currentUser&&repo.sameScope(store,currentUser)?store.dashboard:undefined;
  const requireUser=useCallback(()=>{
    const s=api.current;if(!isValid(s,Date.now())||s!.user.mustChangePassword||lifecycle.current)throw new Error("Sign in again to continue.");
    return s!.user;
  },[api]);
  async function signIn(email:string,password:string){
    if(startupError)throw new Error(startupError);
    if(lifecycle.current)throw new Error("An account operation is in progress.");lifecycle.current=true;await engine.stop();
    try{
      const next=await api.login(email,password);
      try{const prior=(await repo.readState()).scope;await repo.bindUser(next.user);if(prior&&(prior.id!==next.user.id||prior.institutionId!==next.user.institutionId))await forgetDeviceKey(prior);}catch(e){try{await api.start(next);await api.logout();}finally{await api.clear();}throw e;}
      await api.start(next);setNow(Date.now());await refreshLocal();setOnline(true);networkRef.current=true;engine.resume();setSessionEpoch(v=>v+1);
    }finally{lifecycle.current=false;}
    launch(true);
  }
  async function changePassword(oldPassword:string,newPassword:string){
    if(lifecycle.current)throw new Error("An account operation is in progress.");lifecycle.current=true;await engine.stop();
    try{const next=await api.changePassword(oldPassword,newPassword);await repo.bindUser(next.user);await refreshLocal();setNow(Date.now());setSessionEpoch(v=>v+1);}
    finally{lifecycle.current=false;engine.resume();}launch(true);
  }
  async function signOut(discard=false){
    if(lifecycle.current)throw new Error("An account operation is in progress.");lifecycle.current=true;await engine.stop();
    try{
      const local=await repo.readState();if(repo.countPending(local)&&!discard)throw new Error("Unsynced changes exist. Synchronize them or explicitly confirm discarding them.");
      // Do not silently leave a server refresh token active on offline logout.
      if(api.current)await api.logout();else await api.clear();
      try{if(local.scope)await forgetDeviceKey(local.scope);}finally{await repo.clearLocal();await refreshLocal();}
    }finally{lifecycle.current=false;engine.resume();}
  }
  async function discardLocal(){
    if(lifecycle.current)throw new Error("An account operation is in progress.");lifecycle.current=true;await engine.stop();
    try{const local=await repo.readState();if(api.current)await api.logout();else await api.clear();try{if(local.scope)await forgetDeviceKey(local.scope);}finally{await repo.clearLocal();await refreshLocal();}}finally{lifecycle.current=false;engine.resume();}
  }
  async function mutate(action:(u:Identity)=>Promise<unknown>){
    const u=requireUser();if(!durable&&(!networkRef.current||!(await Network.getNetworkStateAsync().then(connected))))throw new Error("Internet is required on web.");
    await action(u);await refreshLocal();
    if(!durable){try{await engine.run(true);await engine.run(true);}catch{throw new Error("Change retained for retry in this browser tab. Do not close it before synchronizing.");}}
    else if(networkRef.current)void engine.run().then(()=>engine.run()).catch(()=>undefined);
  }
  const createFee=(f:Fee)=>mutate(u=>repo.queueFee(u,f.id||createId(),repo.feeInput(f),"create"));
  const updateFee=(f:Fee)=>mutate(u=>repo.queueFee(u,f.id,repo.feeInput(f),"update"));
  const deleteFee=(id:string)=>mutate(u=>repo.queueDeactivate(u,"fee",id));
  const createUser=(u:User,password?:string)=>mutate(actor=>repo.queueMember(actor,u.id||createId(),repo.memberInput(u,password),"create"));
  const updateUser=(u:User)=>mutate(actor=>repo.queueMember(actor,u.id,repo.memberInput(u),"update"));
  const deleteUser=(id:string)=>mutate(u=>repo.queueDeactivate(u,"member",id));
  const createPayment=(input:CashInput,id=createId())=>mutate(u=>repo.queueCash(u,id,input));
  const queueReminder=(input:ReminderInput)=>mutate(u=>repo.queueReminder(u,input));
  const resolveConflict=(opId:string,choice:"mine"|"server")=>mutate(u=>repo.resolve(u,opId,choice));
  async function voidPayment(id:string,reason:string){const u=requireUser();if(!allows(u.role,"payments.void"))throw new Error("Permission denied.");if(!networkRef.current)throw new Error("Internet is required to void a payment.");if(!reason.trim())throw new Error("A void reason is required.");if(store.outbox.some(q=>q.operation.entityId===id))throw new Error("Synchronize this payment first.");const result=await api.call<Payment>(`/payments/${encodeURIComponent(id)}/void`,"POST",{reason:reason.trim()});await repo.savePayment(u,result);await refreshLocal();launch(true);}
  const syncNow=async()=>{if(!networkRef.current)throw new Error("No internet connection.");await engine.run(true);};
  const payerOptions=users.filter(u=>u.role==="payer"&&u.status==="active").map(u=>({label:u.name,value:u.id}));
  const collectorOptions=users.filter(u=>allows(u.role,"payments.cash")&&u.status==="active").map(u=>({label:u.name,value:u.id}));
  const feeOptions=fees.filter(f=>f.status==="active").map(f=>({label:`${f.name} – ${formatCurrency(f.amountCentavos)}`,value:f.id}));
  // Do not expose old privileged conflict payloads after a role change.
  const conflicts:ConflictView[]=currentUser&&repo.sameScope(store,currentUser)?store.conflicts.map(c=>{
    const allowed=allows(currentUser.role,c.operation.entity==="member"?"members.write":c.operation.entity==="fee"?"fees.write":c.operation.entity==="payment"?"payments.cash":"sms.send");
    return {opId:c.operation.opId,entity:c.operation.entity,action:c.operation.action,status:c.result.status,message:allowed?(c.result.message??"The server could not apply this operation."):"Your current role cannot access this change.",canKeepMine:allowed&&c.result.status==="conflict"&&(c.operation.entity==="fee"||c.operation.entity==="member")&&!!c.result.server,...(allowed?{mine:c.optimistic,server:c.result.server}:{})};
  }):[];
  const value={ready,sessionEpoch,startupError,currentUser,isAuthenticated,mustChangePassword:currentUser?.mustChangePassword??false,signIn,signOut,discardLocal,changePassword,activeInstitutionId,users,fees,payments,balances,dashboard,payerOptions,collectorOptions,feeOptions,createFee,updateFee,deleteFee,createUser,updateUser,deleteUser,createPayment,voidPayment,queueReminder,conflicts,resolveConflict,pendingCount,online,syncStatus:(!online?"offline":syncStatus) as SyncStatus,syncError,syncNow,api,privateKeyMaintenanceError};
  return <LedgerContext.Provider value={value}>{children}</LedgerContext.Provider>;
}
type LedgerContextValue = {ready:boolean;sessionEpoch:number;startupError:string;currentUser:Identity|null;isAuthenticated:boolean;mustChangePassword:boolean;signIn:(e:string,p:string)=>Promise<void>;signOut:(discard?:boolean)=>Promise<void>;discardLocal:()=>Promise<void>;changePassword:(o:string,n:string)=>Promise<void>;activeInstitutionId:string;users:User[];fees:Fee[];payments:Payment[];balances:ReturnType<typeof localBalances>;dashboard:StoreState["dashboard"];payerOptions:{label:string;value:string}[];collectorOptions:{label:string;value:string}[];feeOptions:{label:string;value:string}[];createFee:(f:Fee)=>Promise<void>;updateFee:(f:Fee)=>Promise<void>;deleteFee:(id:string)=>Promise<void>;createUser:(u:User,password?:string)=>Promise<void>;updateUser:(u:User)=>Promise<void>;deleteUser:(id:string)=>Promise<void>;createPayment:(input:CashInput,id?:string)=>Promise<void>;voidPayment:(id:string,reason:string)=>Promise<void>;queueReminder:(input:ReminderInput)=>Promise<void>;conflicts:ConflictView[];resolveConflict:(id:string,choice:"mine"|"server")=>Promise<void>;pendingCount:number;online:boolean;syncStatus:SyncStatus;syncError:string;syncNow:()=>Promise<void>;api:ApiClient;privateKeyMaintenanceError:string};
const LedgerContext=createContext<LedgerContextValue|null>(null);
export function useLedger(){const value=useContext(LedgerContext);if(!value)throw new Error("LedgerProvider is required.");return value;}
export function useAuthenticatedLedger(){const value=useLedger();if(!value.isAuthenticated||!value.currentUser)throw new Error("Authenticated workspace required.");return {...value,currentUser:value.currentUser};}
