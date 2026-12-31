import type { User } from "@/types/ledger";

export type Session = {
  accessToken: string;
  refreshToken: string;
  user: User & { institutionId: string; mustChangePassword: boolean };
};

export class ApiError extends Error {
  constructor(message: string, readonly status: number) { super(message); this.name = "ApiError"; }
}

async function request<T>(path: string, body: unknown, accessToken?: string): Promise<T> {
  const base = (process.env.EXPO_PUBLIC_API_URL ?? "https://ledgify.jrmsu-tc.tech").trim().replace(/\/+$/, "");
  if (!base) throw new Error("EXPO_PUBLIC_API_URL is not configured.");
  if (!__DEV__ && !base.startsWith("https://")) throw new Error("The API must use HTTPS.");
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 15000);
  try {
    const response = await fetch(`${base}/v1${path}`, {
      method: "POST",
      headers: { "Content-Type": "application/json", ...(accessToken ? { Authorization: `Bearer ${accessToken}` } : {}) },
      body: JSON.stringify(body), signal: controller.signal,
    });
    if (response.status === 204) return undefined as T;
    const data = await response.json();
    if (!response.ok) throw new ApiError(data.error?.message ?? "The request could not be completed.", response.status);
    return data as T;
  } finally {
    clearTimeout(timeout);
  }
}

export const login = (email: string, password: string) => request<Session>("/auth/login", { email, password });
export const refresh = (refreshToken: string) => request<Session>("/auth/refresh", { refreshToken });
export const changePassword = (session: Session, oldPassword: string, newPassword: string) =>
  request<Session>("/auth/change-password", { oldPassword, newPassword }, session.accessToken);
export const logout = (session: Session) => request<void>("/auth/logout", {}, session.accessToken);
