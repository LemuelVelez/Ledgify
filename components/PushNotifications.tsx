import { useEffect, useRef } from "react";
import { Platform } from "react-native";
import { router, usePathname, useRootNavigationState } from "expo-router";
import * as Notifications from "expo-notifications";
import { allows } from "@/constants/permissions";
import { useLedger } from "@/providers/LedgerProvider";

if(Platform.OS==="android"){
  Notifications.setNotificationHandler({handleNotification:async()=>({shouldShowBanner:true,shouldShowList:true,shouldPlaySound:true,shouldSetBadge:false})});
}

function AndroidPushNotifications(){
  const {api,ready,isAuthenticated,online,currentUser,sessionEpoch}=useLedger();
  const userId=currentUser?.id;
  const role=currentUser?.role;
  const navigation=useRootNavigationState();
  const pathname=usePathname();
  const response=Notifications.useLastNotificationResponse();
  const handled=useRef<string|null>(null);
  useEffect(()=>{
    if(!isAuthenticated||!online||!userId)return;
    let alive=true;
    let subscription:ReturnType<typeof Notifications.addPushTokenListener>|undefined;
    let revision=0;
    let pending:Promise<unknown>=Promise.resolve();
    const active=()=>alive&&api.current?.user.id===userId&&!api.current?.user.mustChangePassword;
    const register=(token:Notifications.DevicePushToken)=>{
      if(token.type!=="android"||typeof token.data!=="string")return;
      const value=token.data;
      pending=pending.catch(()=>undefined).then(async()=>{if(active())await api.call<void>("/push/tokens","POST",{token:value,platform:"android"});}).catch(()=>undefined);
    };
    const setup=async()=>{
      await Notifications.setNotificationChannelAsync("default",{name:"Default",importance:Notifications.AndroidImportance.HIGH});
      if(!active())return;
      let permission=await Notifications.getPermissionsAsync();
      if(!active())return;
      if(!permission.granted&&permission.canAskAgain)permission=await Notifications.requestPermissionsAsync();
      if(!active()||!permission.granted)return;
      subscription=Notifications.addPushTokenListener(token=>{if(active()){revision++;register(token);}});
      const before=revision;
      const token=await Notifications.getDevicePushTokenAsync();
      if(active()&&before===revision)register(token);
    };
    void setup().catch(()=>undefined);
    return()=>{alive=false;subscription?.remove();};
  },[api,isAuthenticated,online,userId,sessionEpoch]);
  useEffect(()=>{
    if(!ready||!isAuthenticated||!userId||!role||!navigation?.key||!response||pathname==="/"||pathname==="/auth")return;
    const request=response.notification.request;
    const key=request.identifier+":"+response.actionIdentifier;
    if(handled.current===key)return;
    handled.current=key;
    try{
      const trigger=request.trigger as {remoteMessage?:{data?:Record<string,unknown>}}|null;
      const data={...trigger?.remoteMessage?.data,...request.content.data};
      if(data.userId!==userId)return;
      switch(data.route){
        case "/payment-receipt":if(typeof data.entityId==="string"&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(data.entityId))router.push({pathname:"/payment-receipt",params:{id:data.entityId}});break;
        case "/pay":if(allows(role,"checkout.create"))router.push("/pay");break;
        case "/payouts":if(allows(role,"payouts.read"))router.push("/payouts");break;
        case "/more":router.push("/more");break;
      }
    }catch{}finally{try{Notifications.clearLastNotificationResponse();}catch{}}
  },[ready,isAuthenticated,userId,role,navigation?.key,pathname,response]);
  return null;
}

export default function PushNotifications(){return Platform.OS==="android"?<AndroidPushNotifications/>:null;}
