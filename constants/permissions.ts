import type { Role } from "@/types/ledger";

const all = ["admin", "bursar", "payer"] as const;
const staff = ["admin", "bursar"] as const;
const permissions = {
  "fees.read": all, "fees.write": ["admin"],
  "payments.read": all, "payments.cash": staff, "payments.void": ["admin"],
  "balances.read": all, "dashboard.read": all, "checkout.create": ["payer"],
  "members.read": all, "members.write": ["admin"], "commissions.read": staff,
  "payouts.read": staff, "payouts.platform.write": ["admin"], "payouts.school.write": ["bursar"],
  "payout_accounts.platform.write": ["admin"], "payout_accounts.school.submit": ["bursar"],
  "payout_accounts.school.approve": ["admin"], "sms.read": staff, "sms.send": staff, "push.register": all,
  "audit.read": ["admin"], "sync.pull": all, "sync.push": all,
  "keys.self": all, "keys.records": all, "keys.rotate": ["admin"],
} as const satisfies Record<string, readonly Role[]>;

export type Permission = keyof typeof permissions;
export function allows(role: Role, permission: Permission): boolean {
  return (permissions[permission] as readonly Role[]).includes(role);
}
