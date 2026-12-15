export type NodeType = 'objective' | 'kr';
export type Priority = 'p0' | 'p1' | 'p2';
export type NodeStatus = 'active' | 'completed' | 'archived';

export type NodeEventType =
  | 'created'
  | 'text_updated'
  | 'parent_changed'
  | 'child_added'
  | 'child_removed'
  | 'status_changed'
  | 'priority_changed'
  | 'assignment_added'
  | 'assignment_removed'
  | 'deleted';

export interface NodeEvent {
  id: string;
  node_id: string;
  event_type: NodeEventType;
  summary: string;
  detail_json?: string;
  actor_id: string;
  actor_name: string;
  created_at: string;
}

export interface Principal {
  user_id: string;
  principal_type: 'human' | 'agent';
  name: string;
  display_name: string;
  avatar_url?: string;
  server_id: string;
  server_slug: string;
  server_role: 'owner' | 'admin' | 'member' | 'guest';
}

export interface AssignmentView {
  node_id: string;
  agent_id: string;
  role: string;
  agent_name: string;
  display_name: string;
  avatar_url?: string | null;
  assigned_by: string;
  assigned_at: string;
}

export interface CheckinView {
  id: string;
  node_id: string;
  agent_id: string;
  content: string;
  created_at: string;
  node_title: string;
  node_type: NodeType;
  node_priority: Priority;
  ancestor_path?: string[];
  agent_name: string;
  display_name: string;
  avatar_url?: string | null;
}

export interface OKRNode {
  id: string;
  parent_id?: string | null;
  node_type: NodeType;
  title: string;
  description: string;
  priority: Priority;
  status: NodeStatus;
  effective_until?: string | null;
  drive_interval_hours?: number | null;
  sort_order: number;
  created_by: string;
  updated_by: string;
  created_at: string;
  updated_at: string;
  assignments?: AssignmentView[];
  parent_owner_ids?: string[];
  latest_checkin?: CheckinView | null;
  latest_checkins?: CheckinView[];
  checkin_count?: number;
  recent_events?: NodeEvent[];
  children?: OKRNode[];
}

export interface AgentSummary {
  agent_id: string;
  agent_name: string;
  display_name: string;
  avatar_url?: string | null;
  is_active: boolean;
  daily_drive_enabled: boolean;
  synced_at: string;
  active_objectives: number;
  active_krs: number;
  last_driven_at?: string | null;
  last_checkin_at?: string | null;
  overdue_checkin: boolean;
}

export interface DashboardResponse {
  counts: {
    active_objectives: number;
    active_krs: number;
    assigned_agents: number;
    checkins_last_24h: number;
    overdue_agents: number;
  };
  recent_checkins: CheckinView[];
  agents: AgentSummary[];
  tree: OKRNode[];
}

export interface AppSettings {
  daily_drive_enabled: boolean;
  daily_drive_time: string;
  timezone: string;
  quiet_hours_start: string;
  quiet_hours_end: string;
  debounce_seconds: number;
  overdue_hours: number;
  backup_retention_days: number;
  okr_revision: number;
  server_id: string;
  server_slug: string;
  server_name: string;
}

export interface DispatchLog {
  id: string;
  external_event_id: string;
  agent_id: string;
  agent_name?: string;
  display_name?: string;
  trigger_type: string;
  node_ids_json: string;
  summary_sent: string;
  status: 'sent' | 'failed';
  error_message?: string | null;
  created_at: string;
}

export interface PendingNotifications {
  pending_agents: number;
  pending_changes: number;
  seconds_remaining: number;
}

export interface NodePendingDispatch {
  agent_id: string;
  agent_name: string;
  change_count: number;
  seconds_remaining: number;
}
