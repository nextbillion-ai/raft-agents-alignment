package model

// NodeType differentiates Objectives from Key Results.
type NodeType string

const (
	NodeTypeObjective NodeType = "objective"
	NodeTypeKR        NodeType = "kr"
)

type Priority string

const (
	PriorityP0 Priority = "p0"
	PriorityP1 Priority = "p1"
	PriorityP2 Priority = "p2"
)

type NodeStatus string

const (
	StatusActive    NodeStatus = "active"
	StatusCompleted NodeStatus = "completed"
	StatusArchived  NodeStatus = "archived"
)

type NodeEventType string

const (
	EventCreated           NodeEventType = "created"
	EventTextUpdated       NodeEventType = "text_updated"
	EventParentChanged     NodeEventType = "parent_changed"
	EventChildAdded        NodeEventType = "child_added"
	EventChildRemoved      NodeEventType = "child_removed"
	EventStatusChanged     NodeEventType = "status_changed"
	EventPriorityChanged   NodeEventType = "priority_changed"
	EventAssignmentAdded   NodeEventType = "assignment_added"
	EventAssignmentRemoved NodeEventType = "assignment_removed"
	EventDeleted           NodeEventType = "deleted"
)

type NodeEvent struct {
	ID         string        `json:"id"`
	NodeID     string        `json:"node_id"`
	EventType  NodeEventType `json:"event_type"`
	Summary    string        `json:"summary"`
	DetailJSON string        `json:"detail_json,omitempty"`
	ActorID    string        `json:"actor_id"`
	ActorName  string        `json:"actor_name"`
	CreatedAt  string        `json:"created_at"`
}

// OKRNode is the internal store/domain model for an Objective or Key Result.
// Human-facing and agent-facing HTTP APIs serialize explicit projections
// (HumanOKRNode and AgentNodeBrief) instead of exposing this struct directly.
type OKRNode struct {
	ID                 string     `json:"id"`
	ParentID           *string    `json:"parent_id,omitempty"`
	NodeType           NodeType   `json:"node_type"`
	Title              string     `json:"title"`
	Description        string     `json:"description"`
	Priority           Priority   `json:"priority"`
	Status             NodeStatus `json:"status"`
	EffectiveUntil     *string    `json:"effective_until,omitempty"`
	DriveIntervalHours *int       `json:"drive_interval_hours,omitempty"`
	SortOrder          int        `json:"sort_order"`
	CreatedBy          string     `json:"created_by"`
	UpdatedBy          string     `json:"updated_by"`
	CreatedAt          string     `json:"created_at"`
	UpdatedAt          string     `json:"updated_at"`

	// Hydrated associations for internal domain logic and backup snapshots
	Assignments    []AssignmentView `json:"assignments,omitempty"`
	LatestCheckin  *CheckinView     `json:"latest_checkin,omitempty"`
	LatestCheckins []CheckinView    `json:"latest_checkins,omitempty"`
	CheckinCount   int              `json:"checkin_count,omitempty"`
	RecentEvents   []NodeEvent      `json:"recent_events,omitempty"`
	Children       []*OKRNode       `json:"children,omitempty"`
}

// HumanOKRNode is the explicit JSON contract returned by human-facing OKR APIs
// (/api/dashboard, /api/tree, /api/nodes...). Clearable fields and collections
// intentionally omit `omitempty` so cleared values serialize explicitly as null
// or [] instead of disappearing from JSON responses.
type HumanOKRNode struct {
	ID                 string           `json:"id"`
	ParentID           *string          `json:"parent_id"`
	NodeType           NodeType         `json:"node_type"`
	Title              string           `json:"title"`
	Description        string           `json:"description"`
	Priority           Priority         `json:"priority"`
	Status             NodeStatus       `json:"status"`
	EffectiveUntil     *string          `json:"effective_until"`
	DriveIntervalHours *int             `json:"drive_interval_hours"`
	SortOrder          int              `json:"sort_order"`
	CreatedBy          string           `json:"created_by"`
	UpdatedBy          string           `json:"updated_by"`
	CreatedAt          string           `json:"created_at"`
	UpdatedAt          string           `json:"updated_at"`

	Assignments    []AssignmentView `json:"assignments"`
	ParentOwnerIDs []string         `json:"parent_owner_ids"`
	LatestCheckin  *CheckinView     `json:"latest_checkin"`
	LatestCheckins []CheckinView    `json:"latest_checkins"`
	CheckinCount   int              `json:"checkin_count"`
	Children       []*HumanOKRNode  `json:"children,omitempty"`
}

// AgentNodeBrief is the explicit allow-listed projection of an Objective or KR
// returned in agent-facing API responses (get-my-okrs). It never carries human-UI
// helper fields, internal user IDs, scheduler metadata, or other agents'
// assignments/check-ins.
type AgentNodeBrief struct {
	ID             string     `json:"id"`
	NodeType       NodeType   `json:"node_type"`
	Title          string     `json:"title"`
	Description    string     `json:"description,omitempty"`
	Priority       Priority   `json:"priority"`
	Status         NodeStatus `json:"status"`
	EffectiveUntil *string    `json:"effective_until,omitempty"`
	CreatedAt      string     `json:"created_at,omitempty"`
	UpdatedAt      string     `json:"updated_at,omitempty"`
}

func (n OKRNode) ToAgentNodeBrief() AgentNodeBrief {
	var effectiveUntil *string
	if n.EffectiveUntil != nil {
		v := *n.EffectiveUntil
		effectiveUntil = &v
	}
	return AgentNodeBrief{
		ID:             n.ID,
		NodeType:       n.NodeType,
		Title:          n.Title,
		Description:    n.Description,
		Priority:       n.Priority,
		Status:         n.Status,
		EffectiveUntil: effectiveUntil,
		CreatedAt:      n.CreatedAt,
		UpdatedAt:      n.UpdatedAt,
	}
}

type AssignmentView struct {
	NodeID      string  `json:"node_id"`
	AgentID     string  `json:"agent_id"`
	Role        string  `json:"role"`
	AgentName   string  `json:"agent_name"`
	DisplayName string  `json:"display_name"`
	AvatarURL   *string `json:"avatar_url,omitempty"`
	AssignedBy  string  `json:"assigned_by"`
	AssignedAt  string  `json:"assigned_at"`
}

// Checkin is a lightweight, human-facing plain text / Markdown update submitted by an Agent.
type Checkin struct {
	ID        string `json:"id"`
	NodeID    string `json:"node_id"`
	AgentID   string `json:"agent_id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type CheckinView struct {
	Checkin
	NodeTitle    string   `json:"node_title"`
	NodeType     NodeType `json:"node_type"`
	NodePriority Priority `json:"node_priority"`
	AncestorPath []string `json:"ancestor_path,omitempty"`
	AgentName    string   `json:"agent_name"`
	DisplayName  string   `json:"display_name"`
	AvatarURL    *string  `json:"avatar_url,omitempty"`
}

type AgentCache struct {
	AgentID           string  `json:"agent_id"`
	AgentName         string  `json:"agent_name"`
	DisplayName       string  `json:"display_name"`
	AvatarURL         *string `json:"avatar_url,omitempty"`
	IsActive          bool    `json:"is_active"`
	DailyDriveEnabled bool    `json:"daily_drive_enabled"`
	SyncedAt          string  `json:"synced_at"`
}

type AgentSummary struct {
	AgentCache
	ActiveObjectives int     `json:"active_objectives"`
	ActiveKRs        int     `json:"active_krs"`
	LastDrivenAt     *string `json:"last_driven_at,omitempty"`
	LastCheckinAt    *string `json:"last_checkin_at,omitempty"`
	OverdueCheckin   bool    `json:"overdue_checkin"`
}

type DispatchLog struct {
	ID              string  `json:"id"`
	ExternalEventID string  `json:"external_event_id"`
	AgentID         string  `json:"agent_id"`
	AgentName       string  `json:"agent_name,omitempty"`
	DisplayName     string  `json:"display_name,omitempty"`
	TriggerType     string  `json:"trigger_type"` // daily_drive | urgent_drive | okr_changed | manual_nudge
	NodeIDsJSON     string  `json:"node_ids_json"`
	SummarySent     string  `json:"summary_sent"`
	Status          string  `json:"status"` // sent | failed
	ErrorMessage    *string `json:"error_message,omitempty"`
	CreatedAt       string  `json:"created_at"`
}

type AppSettings struct {
	DailyDriveEnabled   bool   `json:"daily_drive_enabled"`   // DEFAULT FALSE
	DailyDriveTime      string `json:"daily_drive_time"`      // HH:MM, e.g. "09:30"
	Timezone            string `json:"timezone"`              // e.g. "Asia/Singapore"
	QuietHoursStart     string `json:"quiet_hours_start"`     // optional HH:MM
	QuietHoursEnd       string `json:"quiet_hours_end"`       // optional HH:MM
	DebounceSeconds     int    `json:"debounce_seconds"`      // default 60
	OverdueHours        int    `json:"overdue_hours"`         // default 4
	BackupRetentionDays int    `json:"backup_retention_days"` // default 30
	OKRRevision         int64  `json:"okr_revision"`
	ServerID            string `json:"server_id"`
	ServerSlug          string `json:"server_slug"`
	ServerName          string `json:"server_name"`
}

type Principal struct {
	UserID        string `json:"user_id"`
	PrincipalType string `json:"principal_type"` // "human" | "agent"
	Name          string `json:"name"`
	DisplayName   string `json:"display_name"`
	AvatarURL     string `json:"avatar_url,omitempty"`
	ServerID      string `json:"server_id"`
	ServerSlug    string `json:"server_slug"`
	ServerRole    string `json:"server_role"` // "owner" | "admin" | "member" | "guest"
}

func (p Principal) CanEditOKR() bool {
	return p.PrincipalType == "human" && (p.ServerRole == "owner" || p.ServerRole == "admin")
}

// --- Agent-facing v2 Alignment Views (Own tree + ancestor chain to root, NO unassigned siblings) ---

type SharedKRRef struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Priority    Priority `json:"priority"`
}

type AncestorRef struct {
	ID          string        `json:"id"`
	NodeType    NodeType      `json:"node_type"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Priority    Priority      `json:"priority"`
	SharedKRs   []SharedKRRef `json:"shared_krs,omitempty"`
}

type AgentKRBrief struct {
	ID             string       `json:"id"`
	Title          string       `json:"title"`
	Description    string       `json:"description,omitempty"`
	Priority       Priority     `json:"priority"`
	Status         NodeStatus   `json:"status"`
	EffectiveUntil *string      `json:"effective_until,omitempty"`
	Emphasized     bool         `json:"emphasized"` // true when agent is directly assigned to this KR inside an aligned Objective subtree
	AssignedByName string       `json:"assigned_by_name,omitempty"`
	Assignees      []string     `json:"assignees,omitempty"`
	RecentEvents   []NodeEvent  `json:"recent_events,omitempty"`
	LatestCheckin  *CheckinView `json:"latest_checkin,omitempty"`
}

type AgentSubObjective struct {
	ID             string              `json:"id"`
	Title          string              `json:"title"`
	Description    string              `json:"description,omitempty"`
	Priority       Priority            `json:"priority"`
	Status         NodeStatus          `json:"status"`
	EffectiveUntil *string             `json:"effective_until,omitempty"`
	AssignedToMe   bool                `json:"assigned_to_me,omitempty"`
	AssignedByName string              `json:"assigned_by_name,omitempty"`
	Assignees      []string            `json:"assignees,omitempty"`
	ActiveKRs      []AgentKRBrief      `json:"active_krs,omitempty"`
	SubObjectives  []AgentSubObjective `json:"sub_objectives,omitempty"`
	RecentEvents   []NodeEvent         `json:"recent_events,omitempty"`
	LatestCheckin  *CheckinView        `json:"latest_checkin,omitempty"`
}

type AgentObjectiveItem struct {
	Node           AgentNodeBrief      `json:"node"`
	AssignedByName string              `json:"assigned_by_name,omitempty"`
	Ancestors      []AncestorRef       `json:"ancestors"`
	ActiveKRs      []AgentKRBrief      `json:"active_krs"`
	SubObjectives  []AgentSubObjective `json:"sub_objectives,omitempty"`
	RecentEvents   []NodeEvent         `json:"recent_events,omitempty"`
	LatestCheckin  *CheckinView        `json:"latest_checkin,omitempty"`
}

type AgentKRItem struct {
	Node           AgentNodeBrief `json:"node"`
	AssignedByName string         `json:"assigned_by_name,omitempty"`
	Ancestors      []AncestorRef  `json:"ancestors"`
	RecentEvents   []NodeEvent    `json:"recent_events,omitempty"`
	LatestCheckin  *CheckinView   `json:"latest_checkin,omitempty"`
}

type MyOKRsResponse struct {
	AgentID           string               `json:"agent_id"`
	AgentName         string               `json:"agent_name"`
	AlignedObjectives []AgentObjectiveItem `json:"aligned_objectives"`
	StandaloneKRs     []AgentKRItem        `json:"standalone_krs"`
	Text              string               `json:"text"`
}

type DashboardResponse struct {
	Counts struct {
		ActiveObjectives int `json:"active_objectives"`
		ActiveKRs        int `json:"active_krs"`
		AssignedAgents   int `json:"assigned_agents"`
		CheckinsLast24h  int `json:"checkins_last_24h"`
		OverdueAgents    int `json:"overdue_agents"`
	} `json:"counts"`
	RecentCheckins []CheckinView   `json:"recent_checkins"`
	Agents         []AgentSummary  `json:"agents"`
	Tree           []*HumanOKRNode `json:"tree"`
}

type PendingNotification struct {
	AgentID    string   `json:"agent_id"`
	Changes    []string `json:"changes"`
	NodeIDs    []string `json:"node_ids"`
	FirstAt    string   `json:"first_at"`
	FlushAfter string   `json:"flush_after"`
}

type NodePendingDispatch struct {
	AgentID          string `json:"agent_id"`
	AgentName        string `json:"agent_name"`
	ChangeCount      int    `json:"change_count"`
	SecondsRemaining int64  `json:"seconds_remaining"`
}
