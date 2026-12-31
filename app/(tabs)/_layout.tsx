import { Ionicons } from "@expo/vector-icons";
import { Redirect, Tabs } from "expo-router";
import { ActivityIndicator } from "react-native";
import { usePalette, tabSpacing } from "@/constants/theme";
import { allows } from "@/constants/permissions";
import { useLedger } from "@/providers/LedgerProvider";
export default function TabLayout() {
 const colors=usePalette(); const {currentUser,ready,isAuthenticated}=useLedger();
 if(!ready)return <ActivityIndicator style={{flex:1}} color={colors.primary}/>;
 if(!isAuthenticated||!currentUser)return <Redirect href="/auth"/>;
 const payer=allows(currentUser.role,"checkout.create"),admin=allows(currentUser.role,"fees.write");
 return <Tabs screenOptions={{headerShown:false,tabBarActiveTintColor:colors.primary,tabBarInactiveTintColor:colors.muted,tabBarStyle:{backgroundColor:colors.card,borderTopColor:colors.border,minHeight:tabSpacing.height},tabBarLabelStyle:{fontSize:tabSpacing.label,fontWeight:"600"},tabBarItemStyle:{minHeight:44}}}>
 <Tabs.Screen name="dashboard" options={{title:"Home",tabBarIcon:({color,size})=><Ionicons name="home-outline" color={color} size={size}/>}}/>
 <Tabs.Screen name="fees" options={{title:"Fees",href:admin?"/fees":null,tabBarIcon:({color,size})=><Ionicons name="wallet-outline" color={color} size={size}/>}}/>
 <Tabs.Screen name="pay" options={{title:"Pay",href:payer?"/pay":null,tabBarIcon:({color,size})=><Ionicons name="card-outline" color={color} size={size}/>}}/>
 <Tabs.Screen name="payments" options={{title:payer?"History":"Payments",tabBarIcon:({color,size})=><Ionicons name="receipt-outline" color={color} size={size}/>}}/>
 <Tabs.Screen name="payouts" options={{title:"Payouts",href:allows(currentUser.role,"payouts.read")?"/payouts":null,tabBarIcon:({color,size})=><Ionicons name="cash-outline" color={color} size={size}/>}}/>
 <Tabs.Screen name="members" options={{href:null}}/>
 <Tabs.Screen name="more" options={{title:payer?"Profile":"More",tabBarIcon:({color,size})=><Ionicons name={payer?"person-circle-outline":"ellipsis-horizontal-circle-outline"} color={color} size={size}/>}}/>
 </Tabs>;
}
