package store

import (
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial_schema",
		sql: `
CREATE TABLE IF NOT EXISTS okr_nodes (
    id TEXT PRIMARY KEY,
    parent_id TEXT NULL REFERENCES okr_nodes(id) ON DELETE RESTRICT,
    node_type TEXT NOT NULL CHECK (node_type IN ('objective', 'kr')),
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    priority TEXT NOT NULL DEFAULT 'p1' CHECK (priority IN ('p0', 'p1', 'p2')),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'archived')),
    health TEXT NOT NULL DEFAULT 'unknown' CHECK (health IN ('on_track', 'at_risk', 'off_track', 'unknown')),
    effective_until TEXT NULL,
    drive_interval_hours INTEGER NULL,
    metric_type TEXT NULL,
    metric_unit TEXT NULL,
    metric_direction TEXT NULL,
    start_value REAL NULL,
    current_value REAL NULL,
    target_value REAL NULL,
    measurement_spec TEXT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_by TEXT NOT NULL DEFAULT '',
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_okr_nodes_parent ON okr_nodes(parent_id);
CREATE INDEX IF NOT EXISTS idx_okr_nodes_status ON okr_nodes(status);

CREATE TABLE IF NOT EXISTS agent_cache (
    agent_id TEXT PRIMARY KEY,
    agent_name TEXT NOT NULL,
    display_name TEXT NOT NULL,
    avatar_url TEXT NULL,
    is_active INTEGER NOT NULL DEFAULT 1,
    daily_drive_enabled INTEGER NOT NULL DEFAULT 0,
    synced_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS okr_assignments (
    node_id TEXT NOT NULL REFERENCES okr_nodes(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'owner' CHECK (role IN ('owner', 'contributor')),
    assigned_by TEXT NOT NULL DEFAULT '',
    assigned_at TEXT NOT NULL,
    PRIMARY KEY (node_id, agent_id)
);

CREATE INDEX IF NOT EXISTS idx_okr_assignments_agent ON okr_assignments(agent_id);

CREATE TABLE IF NOT EXISTS checkins (
    id TEXT PRIMARY KEY,
    node_id TEXT NOT NULL REFERENCES okr_nodes(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    impact TEXT NOT NULL CHECK (impact IN ('positive', 'negative', 'neutral')),
    health TEXT NOT NULL CHECK (health IN ('on_track', 'at_risk', 'off_track')),
    metric_value REAL NULL,
    summary TEXT NOT NULL,
    next_action TEXT NOT NULL,
    proposed_changes TEXT NULL,
    proposal_status TEXT NULL CHECK (proposal_status IS NULL OR proposal_status IN ('pending', 'adopted', 'dismissed')),
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_checkins_node_created ON checkins(node_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_checkins_agent_created ON checkins(agent_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_checkins_proposal ON checkins(proposal_status) WHERE proposal_status IS NOT NULL;

CREATE TABLE IF NOT EXISTS dispatch_logs (
    id TEXT PRIMARY KEY,
    external_event_id TEXT NOT NULL UNIQUE,
    agent_id TEXT NOT NULL,
    trigger_type TEXT NOT NULL CHECK (trigger_type IN ('daily_drive', 'urgent_drive', 'okr_changed', 'manual_nudge')),
    node_ids_json TEXT NOT NULL DEFAULT '[]',
    summary_sent TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('sent', 'failed')),
    error_message TEXT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_dispatch_logs_agent_created ON dispatch_logs(agent_id, created_at DESC);

CREATE TABLE IF NOT EXISTS okr_audit_logs (
    id TEXT PRIMARY KEY,
    node_id TEXT NOT NULL,
    action TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    actor_name TEXT NOT NULL,
    diff_json TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_okr_audit_logs_node ON okr_audit_logs(node_id, created_at DESC);

CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 2,
		name:    "v2_node_events_and_freetext_checkins",
		sql: `
CREATE TABLE IF NOT EXISTS node_events (
    id TEXT PRIMARY KEY,
    node_id TEXT NOT NULL REFERENCES okr_nodes(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL CHECK (event_type IN (
        'created', 'text_updated', 'parent_changed', 'child_added', 'child_removed',
        'status_changed', 'priority_changed', 'assignment_added', 'assignment_removed', 'deleted'
    )),
    summary TEXT NOT NULL,
    detail_json TEXT NOT NULL DEFAULT '{}',
    actor_id TEXT NOT NULL,
    actor_name TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_node_events_node_created ON node_events(node_id, created_at DESC);

CREATE TABLE checkins_v2 (
    id TEXT PRIMARY KEY,
    node_id TEXT NOT NULL REFERENCES okr_nodes(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    content TEXT NOT NULL,
    created_at TEXT NOT NULL
);

INSERT INTO checkins_v2 (id, node_id, agent_id, content, created_at)
SELECT
    id,
    node_id,
    agent_id,
    CASE
        WHEN proposed_changes IS NOT NULL AND TRIM(proposed_changes) != ''
            THEN summary || char(10) || char(10) || 'Next: ' || next_action || char(10) || char(10) || 'Suggestion: ' || proposed_changes
        WHEN next_action IS NOT NULL AND TRIM(next_action) != ''
            THEN summary || char(10) || char(10) || 'Next: ' || next_action
        ELSE summary
    END,
    created_at
FROM checkins;

DROP TABLE checkins;
ALTER TABLE checkins_v2 RENAME TO checkins;

CREATE INDEX IF NOT EXISTS idx_checkins_node_created ON checkins(node_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_checkins_agent_created ON checkins(agent_id, created_at DESC);
`,
	},
	{
		version: 3,
		name:    "v3_pending_notifications",
		sql: `
CREATE TABLE IF NOT EXISTS pending_notifications (
    agent_id TEXT PRIMARY KEY,
    changes_json TEXT NOT NULL DEFAULT '[]',
    node_ids_json TEXT NOT NULL DEFAULT '[]',
    first_at TEXT NOT NULL,
    flush_after TEXT NOT NULL
);
`,
	},
}

func runMigrations(db *sql.DB) error {
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS schema_migrations (
    version INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    applied_at TEXT NOT NULL
);`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	for _, m := range migrations {
		var exists int
		if err := db.QueryRow(`SELECT COUNT(1) FROM schema_migrations WHERE version = ?`, m.version).Scan(&exists); err != nil {
			return fmt.Errorf("check migration %d: %w", m.version, err)
		}
		if exists > 0 {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			m.version, m.name, time.Now().UTC().Format(time.RFC3339),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
