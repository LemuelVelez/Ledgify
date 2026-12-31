import { Image } from "react-native";
import { Ionicons } from "@expo/vector-icons";
import { Redirect, router } from "expo-router";
import { useState } from "react";
import {
  ActivityIndicator,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from "react-native";
import { SafeAreaView } from "react-native-safe-area-context";

import { usePalette, type Palette, radius, spacing } from "@/constants/theme";
import { useLedger } from "@/providers/LedgerProvider";

export default function AuthScreen() {
  const colors = usePalette(); const styles = makeStyles(colors);
  const { isAuthenticated, signIn, mustChangePassword, changePassword, ready, startupError, pendingCount, discardLocal } = useLedger();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [secureEntry, setSecureEntry] = useState(true);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [newPassword, setNewPassword] = useState("");

  const [confirmDiscard, setConfirmDiscard] = useState(false);

  if (!ready) return <ActivityIndicator style={{ flex: 1 }} color={colors.primary} />;
  if (isAuthenticated) {
    return <Redirect href="/dashboard" />;
  }

  const submitLogin = async () => {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      if (mustChangePassword) {
        await changePassword(password, newPassword);
        setPassword("");
        setNewPassword("");
      } else {
        await signIn(email, password);
      }
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Unable to sign in.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <SafeAreaView style={styles.safeArea}>
      <KeyboardAvoidingView behavior={Platform.OS === "ios" ? "padding" : undefined} style={styles.keyboardWrap}>
        <ScrollView contentContainerStyle={styles.content} showsVerticalScrollIndicator={false}>
          <View style={styles.authCard}>
            <Pressable style={styles.backButton} onPress={() => router.replace("/")}>
              <Ionicons name="arrow-back" size={18} color={colors.primary} />
              <Text style={styles.backButtonText}>Welcome</Text>
            </Pressable>

            <View style={styles.logoWrap}>
              <Image source={require("@/assets/images/logo.png")} style={{ width: 64, height: 64 }} resizeMode="contain" accessibilityLabel="School seal" />
            </View>

            <View style={styles.authHeader}>
              <Text style={styles.eyebrow}>Authentication</Text>
              <Text style={styles.authTitle}>{mustChangePassword ? "Change temporary password" : "Sign in to Ledgify"}</Text>
              <Text style={styles.authSubtitle}>Use an active school account to open the correct workspace.</Text>
            </View>

            {!mustChangePassword && <View style={styles.fieldWrap}>
              <Text style={styles.fieldLabel}>Email</Text>
              <TextInput
                autoCapitalize="none"
                keyboardType="email-address"
                placeholder="name@school.app"
                placeholderTextColor={colors.muted}
                style={styles.input}
                value={email}
                onChangeText={(value) => {
                  setEmail(value);
                  setError("");
                }}
              />
            </View>}

            <View style={styles.fieldWrap}>
              <Text style={styles.fieldLabel}>{mustChangePassword ? "Current password" : "Password"}</Text>
              <View style={styles.passwordField}>
                <TextInput
                  placeholder="Enter password"
                  placeholderTextColor={colors.muted}
                  secureTextEntry={secureEntry}
                  style={styles.passwordInput}
                  value={password}
                  onChangeText={(value) => {
                    setPassword(value);
                    setError("");
                  }}
                />
                <Pressable style={styles.eyeButton} onPress={() => setSecureEntry((current) => !current)}>
                  <Ionicons name={secureEntry ? "eye-outline" : "eye-off-outline"} size={19} color={colors.muted} />
                </Pressable>
              </View>
            </View>

            {mustChangePassword && <View style={styles.fieldWrap}>
              <Text style={styles.fieldLabel}>New password (at least 12 characters)</Text>
              <TextInput secureTextEntry autoCapitalize="none" value={newPassword} onChangeText={setNewPassword} style={styles.input} autoComplete="new-password" />
            </View>}
            {startupError || error ? <Text accessibilityRole="alert" style={styles.errorText}>{startupError || error}</Text> : null}
            {pendingCount > 0 && !mustChangePassword ? <View style={styles.fieldWrap}>
              <Text style={styles.authSubtitle}>{pendingCount} unsynchronized change(s) remain on this device. Sign in as their owner to synchronize.</Text>
              {confirmDiscard ? <>
                <Text style={styles.errorText}>Discard all unsynchronized records? This cannot be undone.</Text>
                <Pressable disabled={busy} style={styles.primaryButton} onPress={async()=>{setBusy(true);try{await discardLocal();setConfirmDiscard(false);setError("");}catch(e){setError(e instanceof Error?e.message:"Could not discard records.");}finally{setBusy(false);}}}><Text style={styles.primaryButtonText}>Discard local changes</Text></Pressable>
                <Pressable onPress={()=>setConfirmDiscard(false)}><Text style={styles.backButtonText}>Cancel</Text></Pressable>
              </> : <Pressable onPress={()=>setConfirmDiscard(true)}><Text style={styles.errorText}>Discard previous local changes</Text></Pressable>}
            </View> : null}

            <Pressable style={styles.primaryButton} onPress={submitLogin} disabled={busy || !!startupError}>
              <Text style={styles.primaryButtonText}>{busy ? "Please wait…" : mustChangePassword ? "Change password" : "Sign in"}</Text>
              <Ionicons name="arrow-forward" size={19} color={colors.onPrimary} />
            </Pressable>
          </View>

        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}

const makeStyles = (colors: Palette) => StyleSheet.create({
  safeArea: {
    flex: 1,
    backgroundColor: colors.background,
  },
  keyboardWrap: {
    flex: 1,
  },
  content: {
    flexGrow: 1,
    width: "100%",
    maxWidth: 720,
    alignSelf: "center",
    justifyContent: "center",
    gap: spacing.lg,
    padding: spacing.xl,
  },
  authCard: {
    gap: spacing.md,
    padding: spacing.xl,
    borderRadius: 32,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.card,
    shadowColor: colors.shadow,
    shadowOpacity: 0.08,
    shadowRadius: 22,
    shadowOffset: { width: 0, height: 12 },
    elevation: 5,
  },
  backButton: {
    alignSelf: "flex-start",
    flexDirection: "row",
    alignItems: "center",
    gap: 7,
    paddingVertical: 8,
    paddingRight: spacing.sm,
    borderRadius: radius.lg,
  },
  backButtonText: {
    color: colors.primary,
    fontSize: 13,
    fontWeight: "600",
  },
  logoWrap: {
    width: 70,
    height: 70,
    alignItems: "center",
    justifyContent: "center",
    borderRadius: 24,
    backgroundColor: colors.primarySoft,
  },
  authHeader: {
    gap: 5,
  },
  eyebrow: {
    color: colors.primary,
    fontSize: 12,
    fontWeight: "600",
    letterSpacing: 0.7,
    textTransform: "uppercase",
  },
  authTitle: {
    color: colors.text,
    fontSize: 30,
    fontWeight: "600",
    letterSpacing: -0.7,
  },
  authSubtitle: {
    color: colors.muted,
    fontSize: 14,
    fontWeight: "700",
    lineHeight: 20,
  },
  fieldWrap: {
    gap: 8,
  },
  fieldLabel: {
    color: colors.text,
    fontSize: 13,
    fontWeight: "600",
  },
  input: {
    minHeight: 54,
    paddingHorizontal: spacing.md,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    color: colors.text,
    fontSize: 15,
    fontWeight: "700",
    backgroundColor: colors.background,
  },
  passwordField: {
    minHeight: 54,
    flexDirection: "row",
    alignItems: "center",
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.background,
  },
  passwordInput: {
    flex: 1,
    paddingHorizontal: spacing.md,
    color: colors.text,
    fontSize: 15,
    fontWeight: "700",
  },
  eyeButton: {
    width: 50,
    height: 54,
    alignItems: "center",
    justifyContent: "center",
  },
  errorText: {
    color: colors.danger,
    fontSize: 13,
    fontWeight: "600",
  },
  primaryButton: {
    minHeight: 54,
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "center",
    gap: spacing.sm,
    paddingHorizontal: spacing.lg,
    borderRadius: radius.lg,
    backgroundColor: colors.primary,
  },
  primaryButtonText: {
    color: colors.onPrimary,
    fontSize: 15,
    fontWeight: "600",
  },
  accountSection: {
    gap: spacing.sm,
    padding: spacing.lg,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.card,
  },
  accountTitle: {
    color: colors.text,
    fontSize: 14,
    fontWeight: "600",
  },
  accountGrid: {
    flexDirection: "row",
    flexWrap: "wrap",
    gap: spacing.sm,
  },
  accountCard: {
    flexGrow: 1,
    flexShrink: 1,
    flexBasis: 260,
    minHeight: 64,
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
    padding: spacing.md,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.background,
  },
  accountIcon: {
    width: 36,
    height: 36,
    alignItems: "center",
    justifyContent: "center",
    borderRadius: 13,
    backgroundColor: colors.primarySoft,
  },
  accountTextWrap: {
    flex: 1,
    minWidth: 0,
  },
  accountName: {
    color: colors.text,
    fontSize: 13,
    fontWeight: "600",
  },
  accountEmail: {
    marginTop: 2,
    color: colors.muted,
    fontSize: 11,
    fontWeight: "700",
  },
});
