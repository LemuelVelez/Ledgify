import { router } from "expo-router";
import { useState } from "react";
import { Pressable, RefreshControl, ScrollView, StyleSheet, Text, View } from "react-native";
import { ScreenShell } from "@/components/ledger/ScreenShell";
import { StatCard } from "@/components/ledger/StatCard";
import { INSTITUTIONS } from "@/constants/ledger";
import { usePalette, type Palette, radius, spacing } from "@/constants/theme";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import { formatCurrency, periodLabel, manilaPeriod } from "@/utils/ledger";
import type { Role } from "@/types/ledger";

export function AdminDashboardScreen(){return <Dashboard role="admin"/>;}
export function BursarDashboardScreen(){return <Dashboard role="bursar"/>;}
export function PayerDashboardScreen(){return <Dashboard role="payer"/>;}
function Dashboard({role}:{role:Role}){
  const colors = usePalette(); const styles = makeStyles(colors);
  const {currentUser,fees,payments,balances,dashboard,syncNow,online}=useLedger();const [refreshing,setRefreshing]=useState(false);const [error,setError]=useState("");
  const institution=INSTITUTIONS.find(i=>i.id===currentUser.institutionId);
  const outstanding=balances.reduce((n,b)=>n+Math.max(0,b.balanceCentavos),0);const collected=balances.reduce((n,b)=>n+b.postedCentavos,0);const overpaid=balances.reduce((n,b)=>n+Math.max(0,-b.balanceCentavos),0);
  const activeFees=fees.filter(f=>f.status==="active"&&(role!=="payer"||f.program==="All Levels"||f.program===currentUser.program));
  const nextDue=balances.filter(b=>b.balanceCentavos>0).sort((a,b)=>a.dueDay-b.dueDay)[0];
  const period=manilaPeriod();
  const today=new Date(Date.now()+8*3600000).toISOString().slice(0,10);
  const todayTotal=payments.filter(p=>p.status==="posted"&&new Date(Date.parse(p.recordedAt)+8*3600000).toISOString().slice(0,10)===today).reduce((n,p)=>n+p.amountCentavos,0);
  const payout=role==="admin"?dashboard?.platformBalanceCentavos:dashboard?.schoolBalanceCentavos;
  const refresh=async()=>{setRefreshing(true);setError("");try{await syncNow();}catch(e){setError(e instanceof Error?e.message:"Sync failed.");}finally{setRefreshing(false);}};
  return <ScreenShell title={role==="payer"?"My fees":role==="admin"?"Admin dashboard":"Bursar dashboard"} subtitle={`Ledger period ${periodLabel(period)}`} currentRole={currentUser.role}>
    <ScrollView contentContainerStyle={styles.content} refreshControl={<RefreshControl refreshing={refreshing} onRefresh={()=>void refresh()}/>}>
      <View style={styles.card}><Text style={styles.heading}>{institution?.name??"School ledger"}</Text><Text style={styles.meta}>{institution?.campus}</Text><Text style={styles.meta}>Welcome, {currentUser.name}</Text></View>
      {error?<Text accessibilityRole="alert" style={{color:colors.danger}}>{error}</Text>:null}
      <View style={styles.stats}><StatCard label={role==="payer"?"Amount due":"Outstanding"} value={formatCurrency(outstanding)} icon="wallet-outline"/><StatCard label={role==="payer"?"Paid this period":"Collected this period"} value={formatCurrency(collected)} icon="cash-outline"/>
      {role!=="payer"?<><StatCard label="Today's collections" value={formatCurrency(todayTotal)} icon="calendar-outline"/><StatCard label="Overpayments" value={formatCurrency(overpaid)} icon="alert-circle-outline"/><StatCard label={role==="admin"?"Platform balance":"School balance"} value={payout===undefined?"—":formatCurrency(payout)} icon="card-outline"/></>:<StatCard label="Next outstanding due day" value={nextDue?new Date(Date.UTC(period.periodYear,period.periodMonth-1,Math.min(nextDue.dueDay,new Date(Date.UTC(period.periodYear,period.periodMonth,0)).getUTCDate()))).toLocaleDateString("en-PH",{timeZone:"UTC",month:"short",day:"numeric",year:"numeric"}):"None"} icon="calendar-outline"/>}
      </View>
      {role!=="payer"?<Pressable accessibilityRole="button" style={styles.button} onPress={()=>router.push("/payments")}><Text style={styles.buttonText}>Record cash payment</Text></Pressable>:<Pressable accessibilityRole="button" style={styles.button} onPress={()=>router.push("/pay")}><Text style={styles.buttonText}>Pay now</Text></Pressable>}
      {role!=="payer"?<Pressable accessibilityRole="button" style={styles.button} onPress={()=>router.push("/payouts")}><Text style={styles.buttonText}>Withdraw</Text></Pressable>:null}<View style={styles.card}><Text style={styles.heading}>Current fees</Text>{activeFees.length?activeFees.map(f=><View key={f.id} style={styles.row}><View style={styles.flex}><Text style={styles.title}>{f.name}</Text><Text style={styles.meta}>{f.program} · Due day {f.dueDay}{f.pendingSync?" · Pending sync":""}</Text></View><Text style={styles.title}>{formatCurrency(f.amountCentavos)}</Text></View>):<Text style={styles.meta}>No applicable synchronized fees.</Text>}</View>
      <View style={styles.card}><Text style={styles.heading}>Recent payments</Text>{payments.length?payments.slice(0,5).map(p=><View key={p.id} style={styles.row}><View style={styles.flex}><Text style={styles.title}>{p.feeName}</Text><Text style={styles.meta}>{p.payerName} · {periodLabel(p)} · {p.status}{p.pendingSync?" · Pending sync":""}</Text></View><Text style={styles.title}>{formatCurrency(p.amountCentavos)}</Text></View>):<Text style={styles.meta}>No payments yet.</Text>}</View>
      {!online?<Text style={styles.meta}>Amounts are calculated from the local ledger. Payout balances are the last synchronized server amounts.</Text>:null}
    </ScrollView>
  </ScreenShell>;
}
const makeStyles = (colors: Palette) => StyleSheet.create({content:{gap:spacing.md,paddingBottom:spacing.lg},card:{backgroundColor:colors.card,borderRadius:radius.xl,borderColor:colors.border,borderWidth:1,padding:spacing.lg,gap:spacing.sm},stats:{flexDirection:"row",flexWrap:"wrap",gap:spacing.md},heading:{fontSize:17,fontWeight:"600",color:colors.text},title:{fontSize:14,fontWeight:"600",color:colors.text},meta:{fontSize:13,fontWeight:"400",color:colors.muted},row:{flexDirection:"row",gap:spacing.sm,alignItems:"center",paddingVertical:spacing.sm,borderTopWidth:1,borderTopColor:colors.border},flex:{flex:1},button:{minHeight:48,alignItems:"center",justifyContent:"center",backgroundColor:colors.primary,borderRadius:radius.lg},buttonText:{fontSize:15,fontWeight:"600",color:colors.onPrimary}});
