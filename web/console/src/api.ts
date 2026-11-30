// Typed API client for the LSDC console backend.
import { useAppStore } from "./store";

const BASE = "/console/api";

function csrf(): string {
  return useAppStore.getState().auth?.csrf ?? "";
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown
): Promise<T> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  if (method !== "GET") {
    headers["X-CSRF-Token"] = csrf();
  }
  const res = await fetch(BASE + path, {
    method,
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({ message: res.statusText }));
    throw Object.assign(new Error(err.message ?? res.statusText), {
      status: res.status,
    });
  }
  return res.json() as Promise<T>;
}

// ── Auth ────────────────────────────────────────────────────────────────────

export interface LoginResponse {
  message: string;
  csrf: string;
  role: string;
  expiresAt: number;
}

export async function login(
  username: string,
  password: string
): Promise<LoginResponse> {
  const res = await fetch("/console/login", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ username, password }),
  });
  if (!res.ok) {
    const err = await res.json().catch(() => ({}));
    throw Object.assign(new Error(err.message ?? "Login failed"), {
      status: res.status,
    });
  }
  return res.json();
}

export async function logout(): Promise<void> {
  await fetch("/console/logout", {
    method: "POST",
    headers: { "X-CSRF-Token": csrf() },
  });
}

// ── Dashboard ───────────────────────────────────────────────────────────────

export interface DashboardData {
  activeSessions: number;
  validationsPerSec: number;
  passRate: number;
  poolEpoch: number;
  timestamp: number;
}
export const getDashboard = () => request<DashboardData>("GET", "/dashboard");

// ── Sessions ─────────────────────────────────────────────────────────────────

export interface SessionSnapshot {
  id: string;
  clientIP: string;
  createdAt: number;
  expiresAt: number;
  poolEpoch: number;
  state: string;
}
export const getSessions = () =>
  request<{ sessions: SessionSnapshot[]; total: number }>("GET", "/sessions");

export const getSession = (id: string) =>
  request<SessionSnapshot>("GET", `/sessions/${id}`);

export const terminateSession = (id: string) =>
  request<{ terminated: boolean }>("POST", `/sessions/${id}/terminate`);

// ── Pool ──────────────────────────────────────────────────────────────────────

export interface PoolStatus {
  epoch: number;
  path: string;
  frameCount: number;
  swapPending: boolean;
}
export const getPool = () => request<PoolStatus>("GET", "/pool");
export const swapPool = (newPoolPath: string) =>
  request<{ message: string; currentEpoch: number }>("POST", "/pool/swap", {
    newPoolPath,
  });

// ── Config ───────────────────────────────────────────────────────────────────

export interface ConfigData {
  addr: string;
  poolPath: string;
  dev: boolean;
  toleranceFrames: number;
  maxSessions: number;
  sessionTTL: string;
}
export const getConfig = () => request<ConfigData>("GET", "/config");
export const putConfig = (patch: Partial<ConfigData>) =>
  request<ConfigData>("PUT", "/config", patch);

// ── Audit log ────────────────────────────────────────────────────────────────

export interface AuditEntry {
  timestamp: string;
  actor: string;
  action: string;
  target: string;
  result: string;
  remoteIP: string;
  details?: Record<string, unknown>;
}
export const getAuditLog = (limit = 50, offset = 0) =>
  request<{ entries: AuditEntry[]; total: number }>(
    "GET",
    `/audit-log?limit=${limit}&offset=${offset}`
  );

// ── Admins ───────────────────────────────────────────────────────────────────

export interface AdminUser {
  id: string;
  username: string;
  role: string;
  disabled: boolean;
  locked: boolean;
  createdAt: string;
}
export const getAdmins = () =>
  request<{ admins: AdminUser[] }>("GET", "/admins");

export const createAdmin = (
  username: string,
  password: string,
  role: string
) => request<AdminUser>("POST", "/admins", { username, password, role });

export const disableAdmin = (id: string) =>
  request<{ disabled: boolean }>("PUT", `/admins/${id}/disable`, {});

export const resetPassword = (id: string, newPassword: string) =>
  request<{ updated: boolean }>("PUT", `/admins/${id}/reset-password`, {
    newPassword,
  });
