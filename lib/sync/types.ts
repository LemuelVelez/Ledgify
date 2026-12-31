import type { Fee, User, Payment, FeeInput, MemberInput, CashInput, ReminderInput, Identity } from "@/types/ledger";
export type Entity = "fee" | "member" | "payment";
export type RecordValue = Fee | User | Payment;
export type Operation = { opId: string; entityId: string; baseVersion: number; occurredAt: string } & (
  | { entity: "fee"; action: "create" | "update"; payload: FeeInput }
  | { entity: "member"; action: "create" | "update"; payload: MemberInput }
  | { entity: "fee" | "member"; action: "deactivate"; payload: Record<string, never> }
  | { entity: "payment"; action: "create"; payload: CashInput }
  | { entity: "reminder"; action: "create"; payload: ReminderInput }
);
export type QueuedOperation = { operation: Operation; attempted: boolean; optimistic?: RecordValue };
export type Result = { opId: string; entity: Operation["entity"]; entityId: string; status: "applied" | "conflict" | "rejected"; code?: string; message?: string; record?: RecordValue | { smsId: string; scheduledAt: string }; server?: RecordValue };
export type Conflict = { operation: Operation; result: Result; optimistic?: RecordValue };
export type Change = { cursor: string; entity: Entity; entityId: string; action: "upsert" | "delete"; version: number; payload?: RecordValue };
export type PullResponse = { cursor: string; hasMore: boolean; changes: Change[]; feeSnapshot?: Fee[] };
export type Scope = Pick<Identity, "id" | "institutionId" | "role" | "program">;
export type StoreState = { scope: Scope | null; cursor: string; fees: Fee[]; users: User[]; payments: Payment[]; outbox: QueuedOperation[]; conflicts: Conflict[]; sequence: number; deviceId: string; dashboard?: import("@/types/ledger").Dashboard };
export function emptyState(): StoreState { return { scope: null, cursor: "0", fees: [], users: [], payments: [], outbox: [], conflicts: [], sequence: 0, deviceId: "" }; }
