import { useCallback, useRef, useState } from "react";
import { ScrollView } from "react-native";
import { useLocalSearchParams, useFocusEffect } from "expo-router";
import { ScreenShell } from "@/components/ledger/ScreenShell";
import { Action, Card, Copy, Field, Gate, errorMessage } from "@/components/ledger/Workspace";
import { OtpConfirmation } from "@/components/ledger/OtpConfirmation";
import { DropdownField } from "@/components/ledger/DropdownField";
import { useAuthenticatedLedger } from "@/providers/LedgerProvider";
import { allows } from "@/constants/permissions";
import type { Account, Beneficiary, Channel, Challenge, Institution } from "@/lib/api/payout";
import { useOtpChannels } from "@/lib/api/use-otp-channels";
import { formatCurrency } from "@/utils/ledger";
import { spacing } from "@/constants/theme";

export default function PayoutAccount() {
  return <Gate permission="payouts.read"><Workspace /></Gate>;
}

function normalizeNumber(institution: Institution, input: string): string {
  let number = input.trim();
  switch (institution.accountFormat) {
    case "ph_mobile_local":
      number = number.replace(/[ -]/g, "");
      if (/^\+?639\d{9}$/.test(number)) number = "0" + number.replace(/^\+?63/, "");
      if (!/^09\d{9}$/.test(number)) throw new Error("Enter the registered mobile number (09XXXXXXXXX or +639XXXXXXXXX).");
      return number;
    case "maya_bank_12":
      if (!/^\d{12}$/.test(number)) throw new Error("Enter the 12-digit Maya Bank account number, not your Maya Wallet number.");
      return number;
    case "bank_digits":
      if (!/^\d{4,34}$/.test(number)) throw new Error("Enter the bank account number using 4 to 34 digits, including leading zeroes.");
      return number;
    default:
      throw new Error("This institution's account-number format is not supported.");
  }
}

function Workspace() {
  const params = useLocalSearchParams<{ beneficiary?: string }>();
  const { api, currentUser, online } = useAuthenticatedLedger();
  const b: Beneficiary = params.beneficiary === "platform" && allows(currentUser.role, "payout_accounts.platform.write") ? "platform" : "school";
  const canEdit = allows(currentUser.role, b === "platform" ? "payout_accounts.platform.write" : "payout_accounts.school.submit");
  const canApprove = b === "school" && allows(currentUser.role, "payout_accounts.school.approve");
  const path = `/payout-accounts/${b}`;
  const [accounts, setAccounts] = useState<Account[]>([]);
  const [institutions, setInstitutions] = useState<Institution[]>([]);
  const [type, setType] = useState<"bank" | "ewallet">("bank");
  const [query, setQuery] = useState("");
  const [channelCode, setChannelCode] = useState("");
  const [name, setName] = useState("");
  const [number, setNumber] = useState("");
  const [password, setPassword] = useState("");
  const [challenge, setChallenge] = useState<Challenge | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const { channel, setChannel, channelOptions, channelAvailable, refreshChannels } = useOtpChannels(api);
  const lock = useRef(false);
  const pending = accounts.find(a => a.status === "pending");
  const selected = institutions.find(i => i.channelCode === channelCode && i.type === type && i.selectable);
  const search = query.trim().toLowerCase();
  const matching = institutions.filter(i => i.type === type && i.selectable && (i.channelCode === channelCode || !search || `${i.name} ${i.channelCode}`.toLowerCase().includes(search)));
  const unavailable = institutions.filter(i => !i.selectable && (i.type === type || i.type === "unknown"));

  const load = useCallback(async () => {
    if (!online) return;
    setBusy(true);
    setError("");
    try {
      setAccounts(await api.call<Account[]>(path));
      if (canEdit || canApprove) await refreshChannels();
      if (canEdit) {
        const rows = await api.call<Institution[]>("/payout-institutions");
        setInstitutions(rows);
        setChannelCode(previous => rows.some(i => i.channelCode === previous && i.selectable) ? previous : "");
      }
    } catch (e) {
      setInstitutions([]);
      setChannelCode("");
      setError(errorMessage(e));
    } finally { setBusy(false); }
  }, [api, canEdit, canApprove, online, path, refreshChannels]);

  useFocusEffect(useCallback(() => {
    void load();
    return () => { setPassword(""); setNumber(""); setChallenge(null); };
  }, [load]));

  const prepare = async () => {
    if (lock.current || !online || !channelAvailable || !channel) return;
    lock.current = true;
    setBusy(true);
    setError("");
    try {
      if (canApprove) {
        if (!pending) throw new Error("No pending account.");
        setChallenge(await api.call<Challenge>(`${path}/approve`, "POST", { accountId: pending.id, password, channel }));
      } else if (canEdit) {
        if (!selected || !name.trim()) throw new Error("Select an available institution and enter the account holder's name.");
        const accountNumber = normalizeNumber(selected, number);
        setChallenge(await api.call<Challenge>(path, "PUT", { channelCode: selected.channelCode, accountName: name.trim(), accountNumber, password, channel }));
        setNumber("");
      } else throw new Error("Not authorized.");
    } catch (e) { setError(errorMessage(e)); }
    finally { setPassword(""); lock.current = false; setBusy(false); }
  };
  const confirm = async (id: string, code: string) => {
    const a = await api.call<Account>(canApprove ? `${path}/approve` : path, canApprove ? "POST" : "PUT", { challengeId: id, code });
    setChallenge(null);
    setNotice(`Account ending ${a.lastFour}: ${a.status}.`);
    setName(""); setNumber(""); setChannelCode("");
    await load();
  };

  return <ScreenShell back title="Payout account" subtitle={`${b} beneficiary`} currentRole={currentUser.role}>
    <ScrollView keyboardShouldPersistTaps="handled" contentContainerStyle={{ gap: spacing.md, paddingBottom: spacing.lg }}>
      {accounts.map(a => <Card key={a.id}><Copy strong>{a.status} · {a.institutionName}</Copy><Copy>{a.accountName} · ending {a.lastFour}</Copy><Copy>{a.type} · {a.channelCode}</Copy></Card>)}
      {!accounts.length && !busy ? <Copy>No payout account configured.</Copy> : null}
      {!online ? <Copy error>Connect to the internet to manage payout accounts.</Copy> : null}
      {notice ? <Copy>{notice}</Copy> : null}
      {error ? <Copy error>{error}</Copy> : null}
      {challenge ? <OtpConfirmation challenge={challenge} onChallenge={setChallenge} onConfirm={confirm} onCancel={() => setChallenge(null)} /> : canEdit || (canApprove && pending) ? <Card>
        <Copy strong>{canApprove ? "Approve pending school account" : "Submit payout account"}</Copy>
        {canEdit ? <>
          <DropdownField label="Account type" value={type} options={[{ label: "Bank accounts", value: "bank" }, { label: "E-wallets", value: "ewallet" }]} onChange={v => { setType(v as typeof type); setChannelCode(""); setNumber(""); setQuery(""); }} />
          <Field label="Search institution by name or channel code" value={query} onChangeText={setQuery} autoCapitalize="none" />
          <DropdownField label={type === "ewallet" ? "Select e-wallet" : "Select bank"} value={channelCode} options={matching.map(i => ({ value: i.channelCode, label: `${i.name} · ${i.channelCode}` }))} onChange={v => { setChannelCode(v); setNumber(""); }} />
          {!matching.length ? <Copy>{busy ? "Loading available institutions…" : "No supported institutions match your search."}</Copy> : null}
          {selected ? <Copy>Transfer limits: {formatCurrency(selected.minCentavos)} – {formatCurrency(selected.maxCentavos)} · Increment: {formatCurrency(selected.incrementCentavos)}</Copy> : null}
          {unavailable.length ? <Copy>{unavailable.length} additional institutions cannot be selected because their account format or classification is not established.</Copy> : null}
          <Field label="Account holder name" value={name} onChangeText={setName} autoComplete="name" maxLength={100} />
          <Field label={selected?.accountFormat === "ph_mobile_local" ? "Registered mobile number" : "Account number"} value={number} onChangeText={setNumber} keyboardType={selected?.accountFormat === "ph_mobile_local" ? "phone-pad" : "number-pad"} secureTextEntry editable={!!selected} placeholder={selected?.accountFormat === "ph_mobile_local" ? "09XXXXXXXXX or +639XXXXXXXXX" : selected?.accountFormat === "maya_bank_12" ? "12-digit Maya Bank account" : "Include leading zeroes"} />
        </> : <Copy>Approve only after independently verifying the school's account ending {pending?.lastFour}.</Copy>}
        <Field label="Your password" value={password} onChangeText={setPassword} secureTextEntry autoComplete="current-password" />
        <DropdownField label="Code delivery" value={channel} options={channelOptions} onChange={v => setChannel(v as Channel)} />
        {!channelOptions.length ? <Copy error>No eligible code delivery channel. Refresh or contact your administrator.</Copy> : null}
        <Action label="Request confirmation code" disabled={busy || !online || !password || !channelAvailable || (canEdit && (!selected || !name.trim() || !number.trim()))} onPress={() => void prepare()} />
      </Card> : null}
      <Action secondary label="Refresh accounts and institutions" disabled={busy || !online} onPress={() => void load()} />
    </ScrollView>
  </ScreenShell>;
}
