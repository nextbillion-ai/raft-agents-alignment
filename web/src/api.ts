import type {
  AgentSummary,
  AppSettings,
  CheckinView,
  DashboardResponse,
  DispatchLog,
  NodeEvent,
  NodePendingDispatch,
  OKRNode,
  PendingNotifications,
  Principal,
} from './types';

const runtimeBase = window.__APP_CONFIG__?.basePath;
const BASE = (
  runtimeBase !== undefined
    ? runtimeBase
    : import.meta.env.BASE_URL.replace(/\/$/, '').replace(/^\.$/, '')
).replace(/\/$/, '');

export const APP_NAME = window.__APP_CONFIG__?.appName || 'Agent Alignment';

export function isAbortError(err: unknown): boolean {
  return (
    (err instanceof DOMException && err.name === 'AbortError') ||
    (err instanceof Error && err.name === 'AbortError')
  );
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });
  if (res.status === 401) {
    throw new Error('UNAUTHORIZED');
  }
  const text = await res.text();
  const data = text ? JSON.parse(text) : {};
  if (!res.ok) {
    throw new Error(data.error || `HTTP ${res.status}`);
  }
  return data as T;
}

export const api = {
  loginUrl: () => `${BASE}/auth/login`,
  exportUrl: () => `${BASE}/api/backup/export`,

  me: (signal?: AbortSignal) => request<{ principal: Principal; can_edit: boolean }>('/api/me', { signal }),
  logout: () => request<{ ok: boolean }>('/auth/logout', { method: 'POST' }),

  dashboard: (signal?: AbortSignal) => request<DashboardResponse>('/api/dashboard', { signal }),
  tree: (status = 'active', signal?: AbortSignal) =>
    request<{ tree: OKRNode[] }>(`/api/tree?status=${encodeURIComponent(status)}`, { signal }),

  createNode: (payload: Record<string, unknown>) =>
    request<OKRNode>('/api/nodes', { method: 'POST', body: JSON.stringify(payload) }),
  updateNode: (id: string, payload: Record<string, unknown>) =>
    request<OKRNode>(`/api/nodes/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(payload) }),
  deleteNode: (id: string) =>
    request<{ deleted: string }>(`/api/nodes/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  insertParent: (id: string, payload: { title: string; description?: string; priority?: string }) =>
    request<{ parent: OKRNode; child: OKRNode }>(`/api/nodes/${encodeURIComponent(id)}/insert-parent`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  copyParentKRs: (id: string) =>
    request<{ created_count: number; created: OKRNode[] }>(`/api/nodes/${encodeURIComponent(id)}/copy-parent-krs`, {
      method: 'POST',
    }),

  nodeCheckins: (id: string) =>
    request<{ checkins: CheckinView[] }>(`/api/nodes/${encodeURIComponent(id)}/checkins`),
  nodeEvents: (id: string) =>
    request<{ events: NodeEvent[]; dispatches?: DispatchLog[]; pending?: NodePendingDispatch[] }>(
      `/api/nodes/${encodeURIComponent(id)}/events`,
    ),

  agents: () => request<{ agents: AgentSummary[] }>('/api/agents'),
  syncAgents: () =>
    request<{ synced_count: number; agents: AgentSummary[] }>('/api/agents/sync', { method: 'POST' }),
  toggleAgentDrive: (id: string, enabled: boolean) =>
    request<{ agent_id: string; daily_drive_enabled: boolean }>(`/api/agents/${encodeURIComponent(id)}/daily-drive`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    }),
  nudgeAgent: (id: string) =>
    request<{ status: string }>(`/api/agents/${encodeURIComponent(id)}/nudge`, { method: 'POST' }),

  settings: (signal?: AbortSignal) => request<AppSettings>('/api/settings', { signal }),
  updateSettings: (payload: AppSettings) =>
    request<AppSettings>('/api/settings', { method: 'PATCH', body: JSON.stringify(payload) }),
  dispatchLogs: (signal?: AbortSignal) => request<{ logs: DispatchLog[] }>('/api/dispatch-logs', { signal }),
  pendingNotifications: (signal?: AbortSignal) =>
    request<PendingNotifications>('/api/pending-notifications', { signal }),
  flushNotifications: () =>
    request<{ flushed_agents: number }>('/api/pending-notifications/flush', { method: 'POST' }),
};
