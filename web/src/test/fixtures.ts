import type {
  AgentSummary,
  AppSettings,
  AssignmentView,
  CheckinView,
  DashboardResponse,
  OKRNode,
  Principal,
} from '../types';

export function makePrincipal(overrides: Partial<Principal> = {}): Principal {
  return {
    user_id: 'u-owner',
    principal_type: 'human',
    name: 'alice',
    display_name: 'Alice',
    server_id: 'srv-1',
    server_slug: 'nextbillion',
    server_role: 'owner',
    ...overrides,
  };
}

export function makeAgent(overrides: Partial<AgentSummary> = {}): AgentSummary {
  return {
    agent_id: 'ag-1',
    agent_name: 'geo-engineer',
    display_name: 'Geo Engineer',
    avatar_url: null,
    is_active: true,
    daily_drive_enabled: false,
    synced_at: '2026-12-15T06:00:00Z',
    active_objectives: 1,
    active_krs: 0,
    last_driven_at: null,
    last_checkin_at: null,
    overdue_checkin: false,
    ...overrides,
  };
}

export function makeAssignment(
  nodeId: string,
  agent: Pick<AgentSummary, 'agent_id' | 'agent_name' | 'display_name' | 'avatar_url'>,
  overrides: Partial<AssignmentView> = {},
): AssignmentView {
  return {
    node_id: nodeId,
    agent_id: agent.agent_id,
    role: 'owner',
    agent_name: agent.agent_name,
    display_name: agent.display_name,
    avatar_url: agent.avatar_url ?? null,
    assigned_by: 'u-owner',
    assigned_at: '2026-12-10T00:00:00Z',
    ...overrides,
  };
}

export function makeCheckin(overrides: Partial<CheckinView> = {}): CheckinView {
  return {
    id: 'chk-1',
    node_id: 'obj-1',
    agent_id: 'ag-1',
    content: 'CI coverage reached 92% on core packages.',
    created_at: '2026-12-15T05:00:00Z',
    node_title: 'Ensure high quality CICD workflow',
    node_type: 'objective',
    node_priority: 'p1',
    agent_name: 'geo-engineer',
    display_name: 'Geo Engineer',
    avatar_url: null,
    ...overrides,
  };
}

export function makeNode(overrides: Partial<OKRNode> = {}): OKRNode {
  return {
    id: 'obj-1',
    parent_id: null,
    node_type: 'objective',
    title: 'Ensure high quality CICD workflow',
    description: '',
    priority: 'p1',
    status: 'active',
    effective_until: null,
    drive_interval_hours: null,
    sort_order: 1,
    created_by: 'u-owner',
    updated_by: 'u-owner',
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-10T00:00:00Z',
    assignments: [],
    parent_owner_ids: [],
    latest_checkin: null,
    latest_checkins: [],
    checkin_count: 0,
    ...overrides,
  };
}

export function makeSettings(overrides: Partial<AppSettings> = {}): AppSettings {
  return {
    daily_drive_enabled: false,
    daily_drive_time: '09:30',
    timezone: 'Asia/Singapore',
    quiet_hours_start: '22:00',
    quiet_hours_end: '08:00',
    debounce_seconds: 60,
    overdue_hours: 4,
    backup_retention_days: 30,
    okr_revision: 1,
    server_id: 'srv-1',
    server_slug: 'nextbillion',
    server_name: 'NextBillion.ai',
    ...overrides,
  };
}

export function makeDashboard(overrides: Partial<DashboardResponse> = {}): DashboardResponse {
  return {
    counts: {
      active_objectives: 1,
      active_krs: 1,
      assigned_agents: 1,
      checkins_last_24h: 0,
      overdue_agents: 0,
    },
    recent_checkins: [],
    agents: [makeAgent()],
    tree: [makeNode()],
    ...overrides,
  };
}
