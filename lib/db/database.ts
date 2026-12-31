import * as SQLite from "expo-sqlite";
import * as Crypto from "expo-crypto";
import { secureGet, secureSet } from "@/lib/api/secure-storage";
import { emptyState, type StoreState, type QueuedOperation, type Conflict } from "@/lib/sync/types";
import type { Fee, User, Payment } from "@/types/ledger";

export const durable = true;
let connection: Promise<SQLite.SQLiteDatabase> | undefined;
let queue: Promise<unknown> = Promise.resolve();
function serialize<T>(fn: () => Promise<T>): Promise<T> { const task = queue.then(fn); queue = task.catch(() => undefined); return task; }
async function open() {
  if (!connection) connection = (async () => {
    const db = await SQLite.openDatabaseAsync("ledgify-v1.db");
    try {
      let key = await secureGet("ledgify.sqlcipher.v1");
      if (!key) { key = Array.from(await Crypto.getRandomBytesAsync(32), b => b.toString(16).padStart(2, "0")).join(""); await secureSet("ledgify.sqlcipher.v1", key); }
      if (!/^[0-9a-f]{64}$/.test(key)) throw new Error("Invalid local encryption key.");
      await db.execAsync(`PRAGMA key = "x'${key}'";`);
      const cipher = await db.getFirstAsync<{ cipher_version: string }>("PRAGMA cipher_version");
      if (!cipher?.cipher_version) throw new Error("SQLCipher is required. Install a Ledgify development build, not Expo Go.");
      await db.execAsync("PRAGMA foreign_keys = ON; PRAGMA journal_mode = WAL; PRAGMA secure_delete = ON;");
      await db.withTransactionAsync(async () => {
        await db.execAsync(`CREATE TABLE IF NOT EXISTS sync_state (id INTEGER PRIMARY KEY CHECK(id=1), data TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS fees (id TEXT PRIMARY KEY, data TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS members (id TEXT PRIMARY KEY, data TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS payments (id TEXT PRIMARY KEY, data TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS outbox (position INTEGER PRIMARY KEY, data TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS pending_records (op_id TEXT PRIMARY KEY, data TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS sync_conflicts (position INTEGER PRIMARY KEY, data TEXT NOT NULL);
        PRAGMA user_version = 1;`);
      });
      return db;
    } catch (e) { await db.closeAsync(); throw e; }
  })().catch(e => { connection = undefined; throw e; });
  return connection;
}
async function readRows<T>(db: SQLite.SQLiteDatabase, table: "fees" | "members" | "payments" | "outbox" | "sync_conflicts", order: string) {
  return (await db.getAllAsync<{ data: string }>(`SELECT data FROM ${table} ORDER BY ${order}`)).map(r => JSON.parse(r.data) as T);
}
async function load(db: SQLite.SQLiteDatabase): Promise<StoreState> {
  const row = await db.getFirstAsync<{ data: string }>("SELECT data FROM sync_state WHERE id=1");
  const meta = row ? JSON.parse(row.data) as Partial<StoreState> : {};
  const outbox = await readRows<QueuedOperation>(db,"outbox","position");
  const optimistic = new Map((await db.getAllAsync<{op_id:string;data:string}>("SELECT op_id,data FROM pending_records")).map(r=>[r.op_id,JSON.parse(r.data) as QueuedOperation["optimistic"]]));
  for (const q of outbox) q.optimistic=optimistic.get(q.operation.opId)??q.optimistic;
  return { ...emptyState(), ...meta, fees: await readRows<Fee>(db,"fees","id"), users: await readRows<User>(db,"members","id"), payments: await readRows<Payment>(db,"payments","id"), outbox, conflicts: await readRows<Conflict>(db,"sync_conflicts","position") };
}
export function readState() { return serialize(async () => load(await open())); }
// All reads and writes use the same keyed connection and queue. No exclusive
// transaction helper (which would open an unkeyed second connection).
export function writeState<T>(fn: (state: StoreState) => T): Promise<T> {
  return serialize(async () => {
    const db = await open();
    let result!: T;
    await db.withTransactionAsync(async () => {
      const state = await load(db);
      const before = JSON.parse(JSON.stringify(state)) as StoreState;
      result = fn(state);
      const { fees, users, payments, outbox, conflicts, ...meta } = state;
      await db.runAsync("INSERT INTO sync_state(id,data) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", JSON.stringify(meta));
      for (const [table, old, next] of [["fees",before.fees,fees],["members",before.users,users],["payments",before.payments,payments]] as const) {
        const ids = new Set(next.map(r => r.id));
        const previous = new Map(old.map(r => [r.id,JSON.stringify(r)]));
        for (const r of old) if (!ids.has(r.id)) await db.runAsync(`DELETE FROM ${table} WHERE id=?`,r.id);
        for (const r of next) { const data=JSON.stringify(r); if (previous.get(r.id)!==data) await db.runAsync(`INSERT INTO ${table}(id,data) VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`,r.id,data); }
      }
      for (const [table, old, next] of [["outbox",before.outbox,outbox],["sync_conflicts",before.conflicts,conflicts]] as const) {
        if (JSON.stringify(old) === JSON.stringify(next)) continue;
        await db.runAsync(`DELETE FROM ${table}`);
        for (let i=0;i<next.length;i++) {
          const row=next[i];
          if(table==="outbox") { const {optimistic,...operation}=row as QueuedOperation; await db.runAsync(`INSERT INTO ${table}(position,data) VALUES(?,?)`,i,JSON.stringify(operation)); }
          else await db.runAsync(`INSERT INTO ${table}(position,data) VALUES(?,?)`,i,JSON.stringify(row));
        }
        if(table==="outbox") {await db.runAsync("DELETE FROM pending_records");for(const q of outbox)if(q.optimistic)await db.runAsync("INSERT INTO pending_records(op_id,data) VALUES(?,?)",q.operation.opId,JSON.stringify(q.optimistic));}
      }
    });
    return result;
  });
}
