import { createContext, ReactNode, useCallback, useContext, useMemo, useState } from "react";

import { allows } from "@/constants/permissions";
import * as auth from "@/lib/api/auth";
import { Fee, Payment, User } from "@/types/ledger";
import { createId } from "@/utils/ledger";

type LedgerContextValue = {
  activeInstitutionId: string;
  setActiveInstitutionId: (institutionId: string) => void;
  currentUser: User | null;
  mustChangePassword: boolean;
  changePassword: (oldPassword: string, newPassword: string) => Promise<void>;
  isAuthenticated: boolean;
  signIn: (email: string, password: string) => Promise<void>;
  signOut: () => Promise<void>;
  users: User[];
  fees: Fee[];
  payments: Payment[];
  payerOptions: { label: string; value: string }[];
  collectorOptions: { label: string; value: string }[];
  feeOptions: { label: string; value: string }[];
  createUser: (user: User) => void;
  updateUser: (user: User) => void;
  deleteUser: (id: string) => void;
  createFee: (fee: Fee) => void;
  updateFee: (fee: Fee) => void;
  deleteFee: (id: string) => void;
  createPayment: (payment: Payment) => void;
  updatePayment: (payment: Payment) => void;
  deletePayment: (id: string) => void;
};

const LedgerContext = createContext<LedgerContextValue | null>(null);

type LedgerProviderProps = {
  children: ReactNode;
};

export function LedgerProvider({ children }: LedgerProviderProps) {
  const [activeInstitutionId, setActiveInstitutionId] = useState("00000000-0000-4000-8000-000000000001");
  const [session, setSession] = useState<auth.Session | null>(null);
  const currentUser = session?.user ?? null;
  const isAuthenticated = session !== null && !session.user.mustChangePassword;
  const mustChangePassword = session?.user.mustChangePassword ?? false;
  const [users, setUsers] = useState<User[]>([]);
  const [fees, setFees] = useState<Fee[]>([]);
  const [payments, setPayments] = useState<Payment[]>([]);

  const signIn = useCallback(async (email: string, password: string) => {
    const next = await auth.login(email.trim().toLowerCase(), password);
    setActiveInstitutionId(next.user.institutionId);
    setUsers([next.user]);
    setFees([]);
    setPayments([]);
    setSession(next);
  }, []);

  const changePassword = useCallback(async (oldPassword: string, newPassword: string) => {
    if (!session) throw new Error("Sign in required.");
    const next = await auth.changePassword(session, oldPassword, newPassword);
    setSession(next);
    setUsers([next.user]);
  }, [session]);

  const signOut = useCallback(async () => {
    if (!session) return;
    // Revoke the server session before clearing the local identity. If the access
    // token expired, refresh once and revoke the replacement session.
    try {
      await auth.logout(session);
    } catch (error) {
      if (!(error instanceof auth.ApiError) || error.status !== 401) throw error;
      const renewed = await auth.refresh(session.refreshToken);
      setSession(renewed);
      await auth.logout(renewed);
    }
    setSession(null);
    setUsers([]);
    setFees([]);
    setPayments([]);
  }, [session]);

  const payerOptions = useMemo(() => {
    return users
      .filter((user) => user.role === "payer" && user.status === "active")
      .map((user) => ({ label: user.name, value: user.id }));
  }, [users]);

  const collectorOptions = useMemo(() => {
    return users
      .filter((user) => allows(user.role, "payments.cash") && user.status === "active")
      .map((user) => ({ label: `${user.name} (${user.role})`, value: user.id }));
  }, [users]);

  const feeOptions = useMemo(() => {
    return fees
      .filter((fee) => fee.institutionId === activeInstitutionId && fee.status === "active")
      .map((fee) => ({ label: `${fee.name} - ₱${fee.amount}`, value: fee.id }));
  }, [activeInstitutionId, fees]);

  const value = useMemo<LedgerContextValue>(() => {
    return {
      activeInstitutionId,
      setActiveInstitutionId,
      currentUser,
      isAuthenticated,
      mustChangePassword,
      changePassword,
      signIn,
      signOut,
      users,
      fees,
      payments,
      payerOptions,
      collectorOptions,
      feeOptions,
      createUser: (user) => setUsers((current) => prependRecord(current, user)),
      updateUser: (user) => setUsers((current) => updateRecord(current, user)),
      deleteUser: (id) => setUsers((current) => current.filter((user) => user.id !== id)),
      createFee: (fee) => setFees((current) => prependRecord(current, fee)),
      updateFee: (fee) => setFees((current) => updateRecord(current, fee)),
      deleteFee: (id) => setFees((current) => current.filter((fee) => fee.id !== id)),
      createPayment: (payment) => setPayments((current) => prependRecord(current, payment)),
      updatePayment: (payment) => setPayments((current) => updateRecord(current, payment)),
      deletePayment: (id) => setPayments((current) => current.filter((payment) => payment.id !== id)),
    };
  }, [
    activeInstitutionId,
    collectorOptions,
    currentUser,
    feeOptions,
    fees,
    isAuthenticated,
    mustChangePassword,
    changePassword,
    payerOptions,
    payments,
    signIn,
    signOut,
    users,
  ]);

  return <LedgerContext.Provider value={value}>{children}</LedgerContext.Provider>;
}

export function useLedger() {
  const context = useContext(LedgerContext);

  if (!context) {
    throw new Error("useLedger must be used inside LedgerProvider");
  }

  return context;
}

export function useAuthenticatedLedger() {
  const ledger = useLedger();
  if (!ledger.isAuthenticated || !ledger.currentUser) throw new Error("Authenticated workspace required");
  return { ...ledger, currentUser: ledger.currentUser };
}

function prependRecord<T extends { id: string }>(records: T[], record: T) {
  const nextRecord = record.id ? record : { ...record, id: createId() };
  return [nextRecord, ...records];
}

function updateRecord<T extends { id: string }>(records: T[], record: T) {
  return records.map((item) => (item.id === record.id ? record : item));
}
