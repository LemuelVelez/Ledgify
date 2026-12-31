import { emptyState, type StoreState } from "@/lib/sync/types";
// Web is deliberately online-only and nonpersistent. No SQLCipher substitute
// or plaintext browser cache is used for sensitive school records.
export const durable = false;
let state = emptyState();
let queue: Promise<unknown> = Promise.resolve();
const clone = (s: StoreState): StoreState => JSON.parse(JSON.stringify(s)) as StoreState;
function serialize<T>(fn: () => T): Promise<T> { const run = queue.then(fn); queue = run.catch(() => undefined); return run; }
export const readState = () => serialize(() => clone(state));
export function writeState<T>(fn: (s: StoreState) => T) { return serialize(() => { const next=clone(state); const result=fn(next); state=next; return result; }); }
