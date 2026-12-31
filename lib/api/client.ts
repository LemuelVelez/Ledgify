import type { Identity } from "@/types/ledger";
import { secureGet, secureSet, secureDelete } from "./secure-storage";

export type Session = { accessToken: string; refreshToken: string; user: Identity };
export type SavedSession = Session & { lastOnlineAt: number };
export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly code: string, readonly fields: Record<string, string> = {}) { super(message); this.name = "ApiError"; }
}
export const offlineLimit = 7 * 24 * 60 * 60 * 1000;
const sessionKey = "ledgify.session.v1";
const base = (process.env.EXPO_PUBLIC_API_URL ?? "https://ledgify.jrmsu-tc.tech").trim().replace(/\/+$/, "");
export async function request<T>(path: string, method: "GET" | "POST" | "PUT" = "GET", body?: unknown, accessToken?: string): Promise<T> {
  if (!base || (!__DEV__ && !base.startsWith("https://"))) throw new Error("Configure a valid HTTPS API URL.");
  if (!path.startsWith("/") || path.startsWith("//")) throw new Error("Invalid API path.");
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 20000);
  try {
    const response = await fetch(`${base}/v1${path}`, { method, signal: controller.signal, headers: { Accept: "application/json", ...(body === undefined ? {} : { "Content-Type": "application/json" }), ...(accessToken ? { Authorization: `Bearer ${accessToken}` } : {}) }, ...(body === undefined ? {} : { body: JSON.stringify(body) }) });
    if (response.status === 204) return undefined as T;
    const data = await response.json().catch(() => null);
    if (!response.ok) throw new ApiError(data?.error?.message ?? "Request could not be completed.", response.status, data?.error?.code ?? "http_error", data?.error?.fields ?? {});
    if (data === null) throw new Error("Invalid API response.");
    return data as T;
  } finally { clearTimeout(timeout); }
}

// One client owns refresh rotation. Requests that received a 401 from the
// authentication middleware may retry once with the replacement token.
export class ApiClient {
  private session: SavedSession | null = null;
  private refreshing: Promise<SavedSession> | null = null;
  private epoch = 0;
  private persistence: Promise<unknown> = Promise.resolve();
  constructor(private readonly onSession: (session: SavedSession | null) => void) {}
  get current() { return this.session; }
  private persist(s: SavedSession | null) {
    const run = this.persistence.then(() => s ? secureSet(sessionKey, JSON.stringify(s)) : secureDelete(sessionKey));
    this.persistence = run.catch(() => undefined);
    return run;
  }
  async restore() {
    const raw = await secureGet(sessionKey);
    if (!raw) return null;
    const s = JSON.parse(raw) as SavedSession;
    if (!s.user?.id || !s.refreshToken || !Number.isFinite(s.lastOnlineAt)) { await this.clear(); return null; }
    this.session = s;
    this.onSession(s);
    return s;
  }
  async start(s: Session) {
    this.epoch++;
    this.refreshing = null;
    return this.accept(s);
  }
  async accept(s: Session) {
    const epoch = this.epoch;
    const value = { ...s, lastOnlineAt: Date.now() };
    try { await this.persist(value); }
    catch (e) { if (epoch === this.epoch) { await this.clear().catch(() => undefined); } throw e; }
    if (epoch !== this.epoch) throw new Error("Session changed.");
    this.session = value;
    this.onSession(value);
    return value;
  }
  async clear() {
    this.epoch++;
    this.session = null;
    this.onSession(null);
    await this.persist(null);
  }
  async login(email: string, password: string) { return request<Session>("/auth/login", "POST", { email: email.trim().toLowerCase(), password }); }
  private renew(old: SavedSession): Promise<SavedSession> {
    if (!this.session) return Promise.reject(new Error("Sign in required."));
    if (this.session.user.id !== old.user.id || this.session.user.institutionId !== old.user.institutionId) return Promise.reject(new Error("Session changed."));
    if (this.session.accessToken !== old.accessToken) return Promise.resolve(this.session);
    if (this.refreshing) return this.refreshing;
    const epoch = this.epoch;
    const task = (async () => {
      try {
        const next = await request<Session>("/auth/refresh", "POST", { refreshToken: old.refreshToken });
        if (epoch !== this.epoch || !this.session || next.user.id !== old.user.id) throw new Error("Session changed.");
        return await this.accept(next);
      } catch (e) {
        if (e instanceof ApiError && e.status === 401 && epoch === this.epoch) await this.clear();
        throw e;
      }
    })();
    this.refreshing = task;
    void task.finally(() => { if (this.refreshing === task) this.refreshing = null; }).catch(() => undefined);
    return task;
  }
  async call<T>(path: string, method: "GET" | "POST" | "PUT" = "GET", body?: unknown): Promise<T> {
    const s = this.session;
    if (!s) throw new ApiError("Sign in required.", 401, "unauthenticated");
    const epoch = this.epoch;
    let result: T;
    try { result = await request<T>(path, method, body, s.accessToken); }
    catch (e) {
      if (!(e instanceof ApiError) || e.status !== 401 || !["invalid_credentials","unauthenticated"].includes(e.code)) throw e;
      if (epoch !== this.epoch) throw new Error("Session changed.");
      const next = await this.renew(s);
      if (epoch !== this.epoch) throw new Error("Session changed.");
      result = await request<T>(path, method, body, next.accessToken);
    }
    if (epoch !== this.epoch) throw new Error("Session changed.");
    return result;
  }
  async validate() {
    const epoch = this.epoch;
    const user = await this.call<Identity>("/me");
    if (epoch !== this.epoch || !this.session || this.session.user.id !== user.id) throw new Error("Session changed.");
    return this.accept({ ...this.session, user });
  }
  async changePassword(oldPassword: string, newPassword: string) { return this.accept(await this.call<Session>("/auth/change-password", "POST", { oldPassword, newPassword })); }
  async logout() { if (this.session) await this.call<void>("/auth/logout", "POST", {}); await this.clear(); }
}
