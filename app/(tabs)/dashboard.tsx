import { ComponentType } from "react";

import {
  AdminDashboardScreen,
  BursarDashboardScreen,
  PayerDashboardScreen,
} from "@/components/ledger/RoleDashboard";
import { useAuthenticatedLedger as useLedger } from "@/providers/LedgerProvider";
import { Role } from "@/types/ledger";

const roleDashboardScreens: Record<Role, ComponentType> = {
  admin: AdminDashboardScreen,
  bursar: BursarDashboardScreen,
  payer: PayerDashboardScreen,
};

export default function DashboardScreen() {
  const { currentUser } = useLedger();
  const RoleDashboardScreen = roleDashboardScreens[currentUser.role];

  return <RoleDashboardScreen />;
}
