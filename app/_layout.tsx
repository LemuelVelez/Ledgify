import { Stack } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { SafeAreaProvider } from "react-native-safe-area-context";
import { useColorScheme } from "react-native";
import { DarkTheme, DefaultTheme, ThemeProvider } from "@react-navigation/native";
import PushNotifications from "@/components/PushNotifications";
import { LedgerProvider } from "@/providers/LedgerProvider";
import { usePalette } from "@/constants/theme";
export default function RootLayout() {
 const dark=useColorScheme()==="dark"; const palette=usePalette(); const base=dark?DarkTheme:DefaultTheme;
 return <SafeAreaProvider><ThemeProvider value={{...base,colors:{...base.colors,background:palette.background,card:palette.card,text:palette.text,primary:palette.primary,border:palette.border}}}><LedgerProvider><StatusBar style={dark?"light":"dark"}/><Stack screenOptions={{headerShown:false,contentStyle:{backgroundColor:palette.background}}}/><PushNotifications/></LedgerProvider></ThemeProvider></SafeAreaProvider>;
}
