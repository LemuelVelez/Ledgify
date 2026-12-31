import { Image } from "react-native";
import { Ionicons } from "@expo/vector-icons";
import { router } from "expo-router";
import { ReactNode, useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import { ROLE_OPTIONS } from "@/constants/ledger";
import { colors, radius, spacing } from "@/constants/theme";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import { Role } from "@/types/ledger";
import { getLabel } from "@/utils/ledger";

type ScreenShellProps = {
  title: string;
  subtitle: string;
  currentRole: Role;
  children: ReactNode;
};

export function ScreenShell({ title, subtitle, currentRole, children }: ScreenShellProps) {
  const { currentUser, signOut, pendingCount, syncStatus, syncError } = useLedger();

  const [signOutError, setSignOutError] = useState("");
  const [confirmDiscard,setConfirmDiscard] = useState(false);
  const [signingOut,setSigningOut]=useState(false);
  const handleSignOut = async (discard = false) => {
    if(signingOut)return;
    if(!discard){setConfirmDiscard(true);return;}
    setSigningOut(true);
    try { await signOut(discard); router.replace("/auth"); }
    catch (e) { setSignOutError(e instanceof Error ? e.message : "Sign-out failed."); }
    finally { setSigningOut(false); }
  };

  return (
    <SafeAreaView style={styles.safeArea}>
      <View style={styles.container}>
        <View style={styles.header}>
          <View style={styles.titleWrap}>
            <Text style={styles.title}>{title}</Text>
            <Text style={styles.subtitle}>{subtitle}</Text>
          </View>
          <View style={styles.accountCard}>
            <View style={styles.accountIcon}>
              <Image source={require("@/assets/images/logo.png")} style={{ width: 34, height: 34 }} resizeMode="contain" accessibilityLabel="School seal" />
            </View>
            <View style={styles.accountTextWrap}>
              <Text style={styles.accountName} numberOfLines={1}>
                {currentUser.name}
              </Text>
              <Text style={styles.accountRole}>{getLabel(ROLE_OPTIONS, currentRole)}</Text>
            </View>
            <Pressable style={styles.signOutButton} onPress={() => void handleSignOut()} disabled={signingOut} accessibilityLabel="Sign out">
              <Ionicons name="log-out-outline" size={18} color={colors.danger} />
            </Pressable>
          </View>
        </View>
        <Pressable accessibilityRole="button" accessibilityLabel="Synchronization status" onPress={()=>router.push("/sync-status")} style={{minHeight:44,flexDirection:"row",alignItems:"center",gap:spacing.sm}}>
          <Ionicons name={syncStatus==="offline"?"cloud-offline-outline":syncStatus==="syncing"?"sync-outline":syncStatus==="error"?"alert-circle-outline":"cloud-done-outline"} size={19} color={syncStatus==="error"?colors.danger:colors.primary}/>
          <Text style={{color:colors.text,fontWeight:"500"}}>{syncStatus === "syncing" ? "Syncing" : syncStatus === "offline" ? "Offline" : syncStatus === "error" ? "Sync needs attention" : "Online"}{pendingCount ? ` · ${pendingCount} pending` : ""}</Text>
        </Pressable>
        <Pressable accessibilityRole="button" accessibilityLabel="Private records and encryption recovery" onPress={()=>router.push("/encryption-recovery")} style={{minHeight:44,flexDirection:"row",alignItems:"center",gap:spacing.sm}}><Ionicons name="shield-checkmark-outline" size={19} color={colors.primary}/><Text style={{color:colors.text,fontWeight:"500"}}>Private records &amp; recovery</Text></Pressable>
        {syncError ? <Text style={{color:colors.danger,fontSize:12}}>{syncError}</Text> : null}
        {confirmDiscard ? <View style={{padding:spacing.md,gap:spacing.sm,backgroundColor:colors.card,borderRadius:radius.lg}}><Text style={{color:colors.danger}}>{pendingCount>0?`Sign out and discard ${pendingCount} unsynchronized change(s)? This cannot be undone. `:"Sign out of this device? "}Your device encryption key will be removed; recovery requires your passphrase.</Text><Pressable disabled={signingOut} onPress={()=>void handleSignOut(true)} style={{minHeight:44}}><Text style={{color:colors.danger,fontWeight:"600"}}>{pendingCount>0?"Discard and sign out":"Sign out"}</Text></Pressable><Pressable onPress={()=>setConfirmDiscard(false)} style={{minHeight:44}}><Text style={{color:colors.primary}}>Cancel</Text></Pressable></View> : null}
        {signOutError ? <Text accessibilityRole="alert" style={{ color: colors.danger }}>{signOutError}</Text> : null}
        <View style={styles.body}>{children}</View>
      </View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safeArea: {
    flex: 1,
    backgroundColor: colors.background,
  },
  container: {
    flex: 1,
    width: "100%",
    maxWidth: 1180,
    alignSelf: "center",
    paddingHorizontal: spacing.xl,
    paddingTop: spacing.xl,
  },
  header: {
    flexDirection: "row",
    flexWrap: "wrap",
    alignItems: "flex-start",
    gap: spacing.md,
    paddingBottom: spacing.lg,
  },
  titleWrap: {
    flex: 1,
    minWidth: 220,
  },
  title: {
    color: colors.text,
    fontSize: 28,
    fontWeight: "900",
    letterSpacing: -0.8,
  },
  subtitle: {
    marginTop: 5,
    color: colors.muted,
    fontSize: 13,
    fontWeight: "700",
    lineHeight: 18,
  },
  accountCard: {
    flexGrow: 1,
    maxWidth: 320,
    minWidth: 250,
    minHeight: 58,
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
    padding: spacing.sm,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.card,
  },
  accountIcon: {
    width: 38,
    height: 38,
    alignItems: "center",
    justifyContent: "center",
    borderRadius: 14,
    backgroundColor: colors.primarySoft,
  },
  accountTextWrap: {
    flex: 1,
    minWidth: 0,
  },
  accountName: {
    color: colors.text,
    fontSize: 13,
    fontWeight: "900",
  },
  accountRole: {
    marginTop: 2,
    color: colors.muted,
    fontSize: 11,
    fontWeight: "800",
    textTransform: "uppercase",
  },
  signOutButton: {
    width: 38,
    height: 38,
    alignItems: "center",
    justifyContent: "center",
    borderRadius: 14,
    backgroundColor: colors.background,
  },
  body: {
    flex: 1,
    width: "100%",
    alignSelf: "stretch",
  },
});
