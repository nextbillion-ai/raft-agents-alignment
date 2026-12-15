package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid input")
)

type SQLiteStore struct {
	db     *sql.DB
	dbPath string
}

func OpenSQLite(dbPath string) (*SQLiteStore, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	if err := runMigrations(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	s := &SQLiteStore{db: db, dbPath: dbPath}
	if err := s.ensureDefaultSettings(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *SQLiteStore) ensureDefaultSettings(ctx context.Context) error {
	defaults := map[string]string{
		"daily_drive_enabled":   "false",
		"daily_drive_time":      "09:30",
		"timezone":              "Asia/Singapore",
		"quiet_hours_start":     "",
		"quiet_hours_end":       "",
		"debounce_seconds":      "60",
		"overdue_hours":         "4",
		"backup_retention_days": "30",
		"okr_revision":          "1",
		"server_id":             "",
		"server_slug":           "",
		"server_name":           "",
	}
	now := nowUTC()
	for k, v := range defaults {
		if _, err := s.db.ExecContext(ctx,
			`INSERT OR IGNORE INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)`,
			k, v, now,
		); err != nil {
			return fmt.Errorf("seed setting %s: %w", k, err)
		}
	}
	return nil
}

func (s *SQLiteStore) GetSettings(ctx context.Context) (model.AppSettings, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM app_settings`)
	if err != nil {
		return model.AppSettings{}, err
	}
	defer rows.Close()

	m := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return model.AppSettings{}, err
		}
		m[k] = v
	}
	return model.AppSettings{
		DailyDriveEnabled:   m["daily_drive_enabled"] == "true",
		DailyDriveTime:      orDefault(m["daily_drive_time"], "09:30"),
		Timezone:            orDefault(m["timezone"], "Asia/Singapore"),
		QuietHoursStart:     m["quiet_hours_start"],
		QuietHoursEnd:       m["quiet_hours_end"],
		DebounceSeconds:     parseIntDefault(m["debounce_seconds"], 60),
		OverdueHours:        parseIntDefault(m["overdue_hours"], 4),
		BackupRetentionDays: parseIntDefault(m["backup_retention_days"], 30),
		OKRRevision:         parseInt64Default(m["okr_revision"], 1),
		ServerID:            m["server_id"],
		ServerSlug:          m["server_slug"],
		ServerName:          m["server_name"],
	}, nil
}

func (s *SQLiteStore) UpdateSettings(ctx context.Context, st model.AppSettings) (model.AppSettings, error) {
	if st.DebounceSeconds < 0 {
		st.DebounceSeconds = 0
	}
	if st.OverdueHours < 1 {
		st.OverdueHours = 4
	}
	if st.BackupRetentionDays < 1 {
		st.BackupRetentionDays = 30
	}
	if st.Timezone == "" {
		st.Timezone = "Asia/Singapore"
	}
	if st.DailyDriveTime == "" {
		st.DailyDriveTime = "09:30"
	}

	kv := map[string]string{
		"daily_drive_enabled":   strconv.FormatBool(st.DailyDriveEnabled),
		"daily_drive_time":      st.DailyDriveTime,
		"timezone":              st.Timezone,
		"quiet_hours_start":     st.QuietHoursStart,
		"quiet_hours_end":       st.QuietHoursEnd,
		"debounce_seconds":      strconv.Itoa(st.DebounceSeconds),
		"overdue_hours":         strconv.Itoa(st.OverdueHours),
		"backup_retention_days": strconv.Itoa(st.BackupRetentionDays),
	}
	if st.ServerID != "" {
		kv["server_id"] = st.ServerID
	}
	if st.ServerSlug != "" {
		kv["server_slug"] = st.ServerSlug
	}
	if st.ServerName != "" {
		kv["server_name"] = st.ServerName
	}

	now := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.AppSettings{}, err
	}
	for k, v := range kv {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now,
		); err != nil {
			_ = tx.Rollback()
			return model.AppSettings{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return model.AppSettings{}, err
	}
	return s.GetSettings(ctx)
}

func (s *SQLiteStore) SaveServerMeta(ctx context.Context, serverID, serverSlug, serverName string) error {
	now := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for k, v := range map[string]string{
		"server_id":   serverID,
		"server_slug": serverSlug,
		"server_name": serverName,
	} {
		if v == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, ?)
			 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// EnsureSessionSecret loads the persisted session signing key from SQLite,
// generating and storing a new 32-byte random hex secret on first run.
func (s *SQLiteStore) EnsureSessionSecret(ctx context.Context) (string, error) {
	var existing string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'session_secret'`).Scan(&existing)
	if err == nil && strings.TrimSpace(existing) != "" {
		return strings.TrimSpace(existing), nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate session secret: %w", err)
	}
	secret := hex.EncodeToString(b)
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO app_settings (key, value, updated_at) VALUES ('session_secret', ?, ?)
		 ON CONFLICT(key) DO NOTHING`,
		secret, nowUTC(),
	); err != nil {
		return "", fmt.Errorf("store session secret: %w", err)
	}
	var stored string
	if err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'session_secret'`).Scan(&stored); err != nil {
		return "", err
	}
	return strings.TrimSpace(stored), nil
}

func bumpRevisionTx(ctx context.Context, tx *sql.Tx) (int64, error) {
	var curStr string
	err := tx.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'okr_revision'`).Scan(&curStr)
	cur := int64(1)
	if err == nil {
		cur = parseInt64Default(curStr, 1)
	}
	next := cur + 1
	_, err = tx.ExecContext(ctx,
		`INSERT INTO app_settings (key, value, updated_at) VALUES ('okr_revision', ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		strconv.FormatInt(next, 10), nowUTC(),
	)
	return next, err
}

func insertAuditTx(ctx context.Context, tx *sql.Tx, nodeID, action, actorID, actorName string, diff any) error {
	b, _ := json.Marshal(diff)
	_, err := tx.ExecContext(ctx,
		`INSERT INTO okr_audit_logs (id, node_id, action, actor_id, actor_name, diff_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		newID("aud"), nodeID, action, actorID, actorName, string(b), nowUTC(),
	)
	return err
}

func insertNodeEventTx(ctx context.Context, tx *sql.Tx, nodeID string, evType model.NodeEventType, summary string, detail any, actor model.Principal) error {
	detailStr := "{}"
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil {
			detailStr = string(b)
		}
	}
	actorName := actor.Name
	if actorName == "" {
		actorName = actor.DisplayName
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO node_events (id, node_id, event_type, summary, detail_json, actor_id, actor_name, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		newID("evt"), nodeID, string(evType), summary, detailStr, actor.UserID, actorName, nowUTC(),
	)
	return err
}

func (s *SQLiteStore) ListNodeEvents(ctx context.Context, nodeID string, limit int) ([]model.NodeEvent, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, node_id, event_type, summary, detail_json, actor_id, actor_name, created_at
FROM node_events
WHERE node_id = ?
ORDER BY created_at DESC, rowid DESC
LIMIT ?`, nodeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.NodeEvent
	for rows.Next() {
		var e model.NodeEvent
		if err := rows.Scan(&e.ID, &e.NodeID, &e.EventType, &e.Summary, &e.DetailJSON, &e.ActorID, &e.ActorName, &e.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, e)
	}
	return list, nil
}

// --- Nodes CRUD & Structural Evolution ---

type CreateNodeInput struct {
	ParentID           *string
	NodeType           model.NodeType
	Title              string
	Description        string
	Priority           model.Priority
	EffectiveUntil     *string
	DriveIntervalHours *int
	SortOrder          int
	AssigneeIDs        []string
}

func addDelta(m map[string][]string, agentID, delta string) {
	if agentID == "" || delta == "" {
		return
	}
	for _, existing := range m[agentID] {
		if existing == delta {
			return
		}
	}
	m[agentID] = append(m[agentID], delta)
}

func withActor(delta string, actor model.Principal) string {
	name := strings.TrimSpace(actor.Name)
	if name == "" {
		return delta
	}
	return fmt.Sprintf("%s (by @%s)", delta, name)
}

func nodeTypeLabel(t model.NodeType) string {
	if t == model.NodeTypeKR {
		return "KR"
	}
	return "Objective"
}

func (s *SQLiteStore) lookupAgentNames(ctx context.Context) map[string]string {
	rows, err := s.db.QueryContext(ctx, `SELECT agent_id, agent_name FROM agent_cache`)
	res := map[string]string{}
	if err != nil {
		return res
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err == nil {
			res[id] = name
		}
	}
	return res
}

func (s *SQLiteStore) buildTreeMaps(ctx context.Context) (byID map[string]*model.OKRNode, childrenByParent map[string][]*model.OKRNode, err error) {
	allNodes, err := s.ListNodesFlat(ctx, "all")
	if err != nil {
		return nil, nil, err
	}
	byID = make(map[string]*model.OKRNode, len(allNodes))
	childrenByParent = map[string][]*model.OKRNode{}
	for _, n := range allNodes {
		byID[n.ID] = n
		if n.ParentID != nil {
			childrenByParent[*n.ParentID] = append(childrenByParent[*n.ParentID], n)
		}
	}
	return byID, childrenByParent, nil
}

func collectSubtreeAssignees(byID map[string]*model.OKRNode, childrenByParent map[string][]*model.OKRNode, rootID string) map[string]bool {
	out := map[string]bool{}
	visited := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		if visited[id] {
			return
		}
		visited[id] = true
		if n, ok := byID[id]; ok {
			for _, a := range n.Assignments {
				out[a.AgentID] = true
			}
		}
		for _, c := range childrenByParent[id] {
			walk(c.ID)
		}
	}
	walk(rootID)
	return out
}

// collectAncestorObjectiveAssignees returns agent IDs assigned to active ancestor Objectives
// walking up from startNodeID to root (including startNodeID itself when includeSelf is true).
func collectAncestorObjectiveAssignees(byID map[string]*model.OKRNode, startNodeID string, includeSelf bool) map[string]bool {
	out := map[string]bool{}
	cur, ok := byID[startNodeID]
	if !ok || cur == nil {
		return out
	}
	if !includeSelf {
		if cur.ParentID == nil {
			return out
		}
		cur = byID[*cur.ParentID]
	}
	visited := map[string]bool{}
	for cur != nil {
		if visited[cur.ID] {
			break
		}
		visited[cur.ID] = true
		if cur.NodeType == model.NodeTypeObjective && cur.Status == model.StatusActive {
			for _, a := range cur.Assignments {
				out[a.AgentID] = true
			}
		}
		if cur.ParentID == nil {
			break
		}
		cur = byID[*cur.ParentID]
	}
	return out
}

func assignmentHandleNames(assignments []model.AssignmentView) []string {
	if len(assignments) == 0 {
		return nil
	}
	out := make([]string, 0, len(assignments))
	seen := map[string]bool{}
	for _, a := range assignments {
		name := strings.TrimSpace(a.AgentName)
		if name == "" {
			name = strings.TrimSpace(a.AgentID)
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func formatParentPath(byID map[string]*model.OKRNode, parentID *string) string {
	if parentID == nil || *parentID == "" {
		return "top-level"
	}
	p, ok := byID[*parentID]
	if !ok {
		return "top-level"
	}
	titles := buildAncestorTitles(byID, p.ID)
	titles = append(titles, p.Title)
	return strings.Join(titles, " > ")
}

func (s *SQLiteStore) CreateNode(ctx context.Context, in CreateNodeInput, actor model.Principal) (*model.OKRNode, map[string][]string, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return nil, nil, fmt.Errorf("%w: title is required", ErrInvalid)
	}
	if in.NodeType != model.NodeTypeObjective && in.NodeType != model.NodeTypeKR {
		return nil, nil, fmt.Errorf("%w: node_type must be objective or kr", ErrInvalid)
	}
	if in.ParentID == nil || strings.TrimSpace(*in.ParentID) == "" {
		in.ParentID = nil
		if in.NodeType != model.NodeTypeObjective {
			return nil, nil, fmt.Errorf("%w: root node must be an objective", ErrInvalid)
		}
	}
	if in.Priority == "" {
		in.Priority = model.PriorityP1
	}

	byID, childrenByParent, err := s.buildTreeMaps(ctx)
	if err != nil {
		return nil, nil, err
	}
	agentNames := s.lookupAgentNames(ctx)

	var parentNode *model.OKRNode
	if in.ParentID != nil {
		p, ok := byID[*in.ParentID]
		if !ok {
			return nil, nil, fmt.Errorf("%w: parent_id not found", ErrNotFound)
		}
		parentNode = p
	}

	prefix := "obj"
	if in.NodeType == model.NodeTypeKR {
		prefix = "kr"
	}
	id := newID(prefix)
	now := nowUTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO okr_nodes (
    id, parent_id, node_type, title, description, priority, status, health,
    effective_until, drive_interval_hours, sort_order,
    created_by, updated_by, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, 'active', 'unknown', ?, ?, ?, ?, ?, ?, ?)`,
		id, in.ParentID, string(in.NodeType), in.Title, in.Description, string(in.Priority),
		in.EffectiveUntil, in.DriveIntervalHours, in.SortOrder,
		actor.UserID, actor.UserID, now, now,
	)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}

	parentPath := formatParentPath(byID, in.ParentID)
	createdSummary := fmt.Sprintf("Created %s %q", nodeTypeLabel(in.NodeType), in.Title)
	if parentNode != nil {
		createdSummary = fmt.Sprintf("Created %s %q under %q", nodeTypeLabel(in.NodeType), in.Title, parentNode.Title)
	}
	if err := insertNodeEventTx(ctx, tx, id, model.EventCreated, createdSummary, map[string]any{
		"title": in.Title, "node_type": in.NodeType, "parent_id": in.ParentID,
	}, actor); err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	if parentNode != nil {
		if err := insertNodeEventTx(ctx, tx, parentNode.ID, model.EventChildAdded,
			fmt.Sprintf("Added child %s %q (%s)", nodeTypeLabel(in.NodeType), in.Title, id),
			map[string]any{"child_id": id, "child_type": in.NodeType, "child_title": in.Title}, actor,
		); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
	}

	notifications := map[string][]string{}
	parentOwnerSet := map[string]bool{}
	if parentNode != nil {
		for _, a := range parentNode.Assignments {
			parentOwnerSet[a.AgentID] = true
		}
	}

	var initialAssigneeLabels []string
	seen := map[string]bool{}
	for _, aid := range in.AssigneeIDs {
		aid = strings.TrimSpace(aid)
		if aid == "" || seen[aid] {
			continue
		}
		seen[aid] = true
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO okr_assignments (node_id, agent_id, role, assigned_by, assigned_at) VALUES (?, ?, 'owner', ?, ?)`,
			id, aid, actor.UserID, now,
		); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		aName := orDefault(agentNames[aid], aid)
		initialAssigneeLabels = append(initialAssigneeLabels, "@"+aName)
		if err := insertNodeEventTx(ctx, tx, id, model.EventAssignmentAdded,
			fmt.Sprintf("Assigned to @%s", aName),
			map[string]any{"agent_id": aid, "agent_name": aName}, actor,
		); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}

		if in.NodeType == model.NodeTypeKR && parentOwnerSet[aid] {
			addDelta(notifications, aid, withActor(fmt.Sprintf("Added emphasized KR %q (%s) under your Objective %q", in.Title, id, parentNode.Title), actor))
		} else if parentNode != nil {
			addDelta(notifications, aid, withActor(fmt.Sprintf("Newly assigned %s %q (%s) under %q", nodeTypeLabel(in.NodeType), in.Title, id, parentPath), actor))
		} else {
			addDelta(notifications, aid, withActor(fmt.Sprintf("Newly assigned top-level %s %q (%s)", nodeTypeLabel(in.NodeType), in.Title, id), actor))
		}
	}

	assigneeSuffix := ""
	if len(initialAssigneeLabels) > 0 {
		assigneeSuffix = fmt.Sprintf(" (assigned to %s)", strings.Join(initialAssigneeLabels, ", "))
	}

	// Notify subtree/ancestor observers when a KR or Sub-Objective is added under an Objective.
	if parentNode != nil {
		notified := map[string]bool{}
		for aid := range seen {
			notified[aid] = true
		}

		if in.NodeType == model.NodeTypeKR {
			affectedByKR := collectSubtreeAssignees(byID, childrenByParent, parentNode.ID)
			for aid := range affectedByKR {
				if notified[aid] {
					continue // already notified with emphasis/assignment message
				}
				notified[aid] = true
				if parentOwnerSet[aid] {
					addDelta(notifications, aid, withActor(fmt.Sprintf("Under your Objective %q (%s), KR added: %q (%s)%s", parentNode.Title, parentNode.ID, in.Title, id, assigneeSuffix), actor))
				} else {
					addDelta(notifications, aid, withActor(fmt.Sprintf("Shared ancestor KR added under %q: %q (%s)%s", parentNode.Title, in.Title, id, assigneeSuffix), actor))
				}
			}
			// Also notify active ancestor Objective owners above parentNode (full-subtree visibility).
			for aid := range collectAncestorObjectiveAssignees(byID, parentNode.ID, false) {
				if notified[aid] {
					continue
				}
				notified[aid] = true
				addDelta(notifications, aid, withActor(fmt.Sprintf("Under %q (%s), KR added: %q (%s)%s", parentNode.Title, parentNode.ID, in.Title, id, assigneeSuffix), actor))
			}
		} else if in.NodeType == model.NodeTypeObjective {
			// Notify active parent and ancestor Objective owners when a new Sub-Objective is created in their subtree.
			for aid := range collectAncestorObjectiveAssignees(byID, parentNode.ID, true) {
				if notified[aid] {
					continue
				}
				notified[aid] = true
				addDelta(notifications, aid, withActor(fmt.Sprintf("Under %q (%s), sub-Objective added: %q (%s)%s", parentNode.Title, parentNode.ID, in.Title, id, assigneeSuffix), actor))
			}
		}
	}

	if _, err := bumpRevisionTx(ctx, tx); err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	if err := insertAuditTx(ctx, tx, id, "create", actor.UserID, actor.Name, in); err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	created, err := s.GetNode(ctx, id)
	return created, notifications, err
}

type UpdateNodeInput struct {
	ParentID           *string
	ClearParent        bool
	Title              *string
	Description        *string
	Priority           *model.Priority
	Status             *model.NodeStatus
	EffectiveUntil     *string
	ClearEffective     bool
	DriveIntervalHours *int
	ClearDriveInterval bool
	SortOrder          *int
	AssigneeIDs        *[]string // if non-nil, replaces assignments
}

func isDescendant(byID map[string]*model.OKRNode, candidateID, ancestorID string) bool {
	visited := map[string]bool{}
	cur := byID[candidateID]
	for cur != nil {
		if cur.ID == ancestorID {
			return true
		}
		if visited[cur.ID] || cur.ParentID == nil {
			break
		}
		visited[cur.ID] = true
		cur = byID[*cur.ParentID]
	}
	return false
}

func (s *SQLiteStore) UpdateNode(ctx context.Context, id string, in UpdateNodeInput, actor model.Principal) (*model.OKRNode, map[string][]string, error) {
	byID, childrenByParent, err := s.buildTreeMaps(ctx)
	if err != nil {
		return nil, nil, err
	}
	existing, ok := byID[id]
	if !ok {
		return nil, nil, ErrNotFound
	}
	agentNames := s.lookupAgentNames(ctx)

	oldTitle := existing.Title
	oldDesc := existing.Description
	oldPriority := existing.Priority
	oldStatus := existing.Status
	var oldParentID *string
	if existing.ParentID != nil {
		cp := *existing.ParentID
		oldParentID = &cp
	}
	oldParentPath := formatParentPath(byID, oldParentID)
	oldAssignees := map[string]bool{}
	for _, a := range existing.Assignments {
		oldAssignees[a.AgentID] = true
	}

	next := *existing
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" {
			return nil, nil, fmt.Errorf("%w: title cannot be empty", ErrInvalid)
		}
		next.Title = t
	}
	if in.Description != nil {
		next.Description = *in.Description
	}
	if in.Priority != nil {
		next.Priority = *in.Priority
	}
	if in.Status != nil {
		next.Status = *in.Status
	}
	if in.ClearParent {
		if next.NodeType != model.NodeTypeObjective {
			return nil, nil, fmt.Errorf("%w: KR must have a parent", ErrInvalid)
		}
		next.ParentID = nil
	} else if in.ParentID != nil {
		pid := strings.TrimSpace(*in.ParentID)
		if pid == "" {
			if next.NodeType != model.NodeTypeObjective {
				return nil, nil, fmt.Errorf("%w: KR must have a parent", ErrInvalid)
			}
			next.ParentID = nil
		} else {
			if pid == id {
				return nil, nil, fmt.Errorf("%w: node cannot be its own parent", ErrInvalid)
			}
			if _, ok := byID[pid]; !ok {
				return nil, nil, fmt.Errorf("%w: target parent_id not found", ErrNotFound)
			}
			if isDescendant(byID, pid, id) {
				return nil, nil, fmt.Errorf("%w: cannot move a node under its own descendant", ErrInvalid)
			}
			next.ParentID = &pid
		}
	}
	if in.ClearEffective {
		next.EffectiveUntil = nil
	} else if in.EffectiveUntil != nil {
		next.EffectiveUntil = emptyToNil(in.EffectiveUntil)
	}
	if in.ClearDriveInterval {
		next.DriveIntervalHours = nil
	} else if in.DriveIntervalHours != nil {
		if *in.DriveIntervalHours <= 0 {
			next.DriveIntervalHours = nil
		} else {
			next.DriveIntervalHours = in.DriveIntervalHours
		}
	}
	if in.SortOrder != nil {
		next.SortOrder = *in.SortOrder
	}

	parentChanged := !sameStrPtr(oldParentID, next.ParentID)
	textChanged := oldTitle != next.Title || oldDesc != next.Description
	statusChanged := oldStatus != next.Status
	priorityChanged := oldPriority != next.Priority

	now := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}

	_, err = tx.ExecContext(ctx, `
UPDATE okr_nodes SET
    parent_id = ?, title = ?, description = ?, priority = ?, status = ?,
    effective_until = ?, drive_interval_hours = ?, sort_order = ?,
    updated_by = ?, updated_at = ?
WHERE id = ?`,
		next.ParentID, next.Title, next.Description, string(next.Priority), string(next.Status),
		next.EffectiveUntil, next.DriveIntervalHours, next.SortOrder,
		actor.UserID, now, id,
	)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}

	notifications := map[string][]string{}
	label := nodeTypeLabel(next.NodeType)

	// Determine agents who observe this node structurally:
	// - direct assignees (both old & new)
	// - if Objective: assignees on descendant nodes
	// - if KR: assignees on parent Objective and its descendants
	// - assignees on all active ancestor Objectives above this node (old and new parent chains)
	structuralObservers := map[string]bool{}
	for aid := range oldAssignees {
		structuralObservers[aid] = true
	}
	if next.NodeType == model.NodeTypeObjective {
		for aid := range collectSubtreeAssignees(byID, childrenByParent, id) {
			structuralObservers[aid] = true
		}
	} else {
		if oldParentID != nil {
			for aid := range collectSubtreeAssignees(byID, childrenByParent, *oldParentID) {
				structuralObservers[aid] = true
			}
		}
		if next.ParentID != nil {
			for aid := range collectSubtreeAssignees(byID, childrenByParent, *next.ParentID) {
				structuralObservers[aid] = true
			}
		}
	}
	if oldParentID != nil {
		for aid := range collectAncestorObjectiveAssignees(byID, *oldParentID, true) {
			structuralObservers[aid] = true
		}
	}
	if next.ParentID != nil {
		for aid := range collectAncestorObjectiveAssignees(byID, *next.ParentID, true) {
			structuralObservers[aid] = true
		}
	}

	if textChanged {
		sum := fmt.Sprintf("Updated description of %q", next.Title)
		if oldTitle != next.Title {
			sum = fmt.Sprintf("Renamed %q -> %q", oldTitle, next.Title)
		}
		if err := insertNodeEventTx(ctx, tx, id, model.EventTextUpdated, sum, map[string]any{
			"old_title": oldTitle, "new_title": next.Title, "description_changed": oldDesc != next.Description,
		}, actor); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		for aid := range structuralObservers {
			addDelta(notifications, aid, withActor(fmt.Sprintf("%s (%s): %s", label, id, sum), actor))
		}
	}

	if parentChanged {
		newParentPath := formatParentPath(byID, next.ParentID)
		sum := fmt.Sprintf("Parent changed: %q -> %q", oldParentPath, newParentPath)
		if err := insertNodeEventTx(ctx, tx, id, model.EventParentChanged, sum, map[string]any{
			"old_parent_id": oldParentID, "new_parent_id": next.ParentID,
			"old_path": oldParentPath, "new_path": newParentPath,
		}, actor); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		if oldParentID != nil {
			_ = insertNodeEventTx(ctx, tx, *oldParentID, model.EventChildRemoved,
				fmt.Sprintf("Child %s %q (%s) moved out", label, next.Title, id),
				map[string]any{"child_id": id, "new_parent_id": next.ParentID}, actor)
		}
		if next.ParentID != nil {
			_ = insertNodeEventTx(ctx, tx, *next.ParentID, model.EventChildAdded,
				fmt.Sprintf("Child %s %q (%s) moved under this Objective", label, next.Title, id),
				map[string]any{"child_id": id, "old_parent_id": oldParentID}, actor)
		}
		seesOldSide := map[string]bool{}
		seesNewSide := map[string]bool{}
		stillAssigned := map[string]bool{}
		if in.AssigneeIDs == nil {
			for aid := range oldAssignees {
				stillAssigned[aid] = true
			}
		} else {
			for _, aid := range *in.AssigneeIDs {
				aid = strings.TrimSpace(aid)
				if aid != "" && oldAssignees[aid] {
					stillAssigned[aid] = true
				}
			}
		}
		for aid := range oldAssignees {
			seesOldSide[aid] = true
		}
		for aid := range stillAssigned {
			seesNewSide[aid] = true
		}
		if next.NodeType == model.NodeTypeObjective {
			for _, child := range childrenByParent[id] {
				for aid := range collectSubtreeAssignees(byID, childrenByParent, child.ID) {
					seesOldSide[aid] = true
					seesNewSide[aid] = true
				}
			}
		}
		if oldParentID != nil {
			for aid := range collectAncestorObjectiveAssignees(byID, *oldParentID, true) {
				seesOldSide[aid] = true
			}
			if next.NodeType == model.NodeTypeKR {
				for aid := range collectSubtreeAssignees(byID, childrenByParent, *oldParentID) {
					seesOldSide[aid] = true
				}
			}
		}
		if next.ParentID != nil {
			for aid := range collectAncestorObjectiveAssignees(byID, *next.ParentID, true) {
				seesNewSide[aid] = true
			}
			if next.NodeType == model.NodeTypeKR {
				for aid := range collectSubtreeAssignees(byID, childrenByParent, *next.ParentID) {
					seesNewSide[aid] = true
				}
			}
		}
		for aid := range structuralObservers {
			inOld := seesOldSide[aid]
			inNew := seesNewSide[aid]
			switch {
			case inOld && inNew:
				addDelta(notifications, aid, withActor(fmt.Sprintf("%s %q (%s) parent changed: %q -> %q", label, next.Title, id, oldParentPath, newParentPath), actor))
			case inOld:
				addDelta(notifications, aid, withActor(fmt.Sprintf("%s %q (%s) moved out of %q", label, next.Title, id, oldParentPath), actor))
			case inNew:
				addDelta(notifications, aid, withActor(fmt.Sprintf("%s %q (%s) moved under %q", label, next.Title, id, newParentPath), actor))
			}
		}
	}

	if statusChanged {
		sum := fmt.Sprintf("Status changed: %s -> %s", oldStatus, next.Status)
		if err := insertNodeEventTx(ctx, tx, id, model.EventStatusChanged, sum, map[string]any{
			"old_status": oldStatus, "new_status": next.Status,
		}, actor); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		for aid := range structuralObservers {
			addDelta(notifications, aid, withActor(fmt.Sprintf("%s %q (%s) status changed to %s", label, next.Title, id, next.Status), actor))
		}
	}

	if priorityChanged {
		sum := fmt.Sprintf("Priority changed: %s -> %s", strings.ToUpper(string(oldPriority)), strings.ToUpper(string(next.Priority)))
		if err := insertNodeEventTx(ctx, tx, id, model.EventPriorityChanged, sum, map[string]any{
			"old_priority": oldPriority, "new_priority": next.Priority,
		}, actor); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		for aid := range structuralObservers {
			addDelta(notifications, aid, withActor(fmt.Sprintf("%s %q (%s): %s", label, next.Title, id, sum), actor))
		}
	}

	if in.AssigneeIDs != nil {
		newAssignees := map[string]bool{}
		for _, aid := range *in.AssigneeIDs {
			aid = strings.TrimSpace(aid)
			if aid != "" {
				newAssignees[aid] = true
			}
		}

		parentOwnerSet := map[string]bool{}
		if next.ParentID != nil {
			if p, ok := byID[*next.ParentID]; ok {
				for _, a := range p.Assignments {
					parentOwnerSet[a.AgentID] = true
				}
			}
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM okr_assignments WHERE node_id = ?`, id); err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		for aid := range newAssignees {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO okr_assignments (node_id, agent_id, role, assigned_by, assigned_at) VALUES (?, ?, 'owner', ?, ?)`,
				id, aid, actor.UserID, now,
			); err != nil {
				_ = tx.Rollback()
				return nil, nil, err
			}
		}

		ancestorObservers := map[string]bool{}
		if next.ParentID != nil {
			for aid := range collectAncestorObjectiveAssignees(byID, *next.ParentID, true) {
				ancestorObservers[aid] = true
			}
		}

		for aid := range newAssignees {
			if !oldAssignees[aid] {
				aName := orDefault(agentNames[aid], aid)
				evSum := fmt.Sprintf("Assigned to @%s", aName)
				delta := fmt.Sprintf("Newly assigned %s %q (%s)", label, next.Title, id)
				if next.NodeType == model.NodeTypeKR && parentOwnerSet[aid] {
					evSum = fmt.Sprintf("KR emphasized for @%s", aName)
					delta = fmt.Sprintf("Added emphasis on KR %q (%s)", next.Title, id)
				}
				if err := insertNodeEventTx(ctx, tx, id, model.EventAssignmentAdded, evSum, map[string]any{
					"agent_id": aid, "agent_name": aName,
				}, actor); err != nil {
					_ = tx.Rollback()
					return nil, nil, err
				}
				addDelta(notifications, aid, withActor(delta, actor))
				for ancAgentID := range ancestorObservers {
					if ancAgentID == aid {
						continue
					}
					addDelta(notifications, ancAgentID, withActor(fmt.Sprintf("%s %q (%s) assigned to @%s", label, next.Title, id, aName), actor))
				}
			}
		}
		for aid := range oldAssignees {
			if !newAssignees[aid] {
				aName := orDefault(agentNames[aid], aid)
				if err := insertNodeEventTx(ctx, tx, id, model.EventAssignmentRemoved,
					fmt.Sprintf("Unassigned @%s", aName),
					map[string]any{"agent_id": aid, "agent_name": aName}, actor,
				); err != nil {
					_ = tx.Rollback()
					return nil, nil, err
				}
				addDelta(notifications, aid, withActor(fmt.Sprintf("Unassigned from %s %q (%s)", label, next.Title, id), actor))
				for ancAgentID := range ancestorObservers {
					if ancAgentID == aid {
						continue
					}
					addDelta(notifications, ancAgentID, withActor(fmt.Sprintf("%s %q (%s) unassigned @%s", label, next.Title, id, aName), actor))
				}
			}
		}
	}

	if _, err := bumpRevisionTx(ctx, tx); err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	if err := insertAuditTx(ctx, tx, id, "update", actor.UserID, actor.Name, in); err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}

	updated, err := s.GetNode(ctx, id)
	return updated, notifications, err
}

// InsertParentObjective atomically creates a new parent Objective above targetID and reparents targetID under it.
func (s *SQLiteStore) InsertParentObjective(ctx context.Context, targetID, title, description string, priority model.Priority, actor model.Principal) (newParent *model.OKRNode, updatedChild *model.OKRNode, notifications map[string][]string, err error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, nil, nil, fmt.Errorf("%w: title is required", ErrInvalid)
	}
	if priority == "" {
		priority = model.PriorityP1
	}

	byID, childrenByParent, err := s.buildTreeMaps(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	target, ok := byID[targetID]
	if !ok {
		return nil, nil, nil, ErrNotFound
	}
	if target.NodeType != model.NodeTypeObjective {
		return nil, nil, nil, fmt.Errorf("%w: can only insert a parent Objective above an Objective", ErrInvalid)
	}

	oldParentID := target.ParentID
	oldParentPath := formatParentPath(byID, oldParentID)
	newParentID := newID("obj")
	now := nowUTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, nil, err
	}

	_, err = tx.ExecContext(ctx, `
INSERT INTO okr_nodes (
    id, parent_id, node_type, title, description, priority, status, health,
    sort_order, created_by, updated_by, created_at, updated_at
) VALUES (?, ?, 'objective', ?, ?, ?, 'active', 'unknown', ?, ?, ?, ?, ?)`,
		newParentID, oldParentID, title, description, string(priority),
		target.SortOrder, actor.UserID, actor.UserID, now, now,
	)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, nil, err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE okr_nodes SET parent_id = ?, updated_by = ?, updated_at = ? WHERE id = ?`,
		newParentID, actor.UserID, now, targetID,
	); err != nil {
		_ = tx.Rollback()
		return nil, nil, nil, err
	}

	newParentPath := title
	if oldParentPath != "top-level" {
		newParentPath = oldParentPath + " > " + title
	}

	_ = insertNodeEventTx(ctx, tx, newParentID, model.EventCreated,
		fmt.Sprintf("Inserted parent Objective %q above %q", title, target.Title),
		map[string]any{"child_id": targetID, "parent_id": oldParentID}, actor)
	_ = insertNodeEventTx(ctx, tx, newParentID, model.EventChildAdded,
		fmt.Sprintf("Adopted Objective %q (%s)", target.Title, target.ID),
		map[string]any{"child_id": targetID}, actor)
	_ = insertNodeEventTx(ctx, tx, targetID, model.EventParentChanged,
		fmt.Sprintf("Parent changed: %q -> %q", oldParentPath, newParentPath),
		map[string]any{"old_parent_id": oldParentID, "new_parent_id": newParentID}, actor)
	if oldParentID != nil {
		_ = insertNodeEventTx(ctx, tx, *oldParentID, model.EventChildAdded,
			fmt.Sprintf("Inserted intermediate Objective %q (%s) above %q", title, newParentID, target.Title),
			map[string]any{"child_id": newParentID}, actor)
	}

	if _, err := bumpRevisionTx(ctx, tx); err != nil {
		_ = tx.Rollback()
		return nil, nil, nil, err
	}
	if err := insertAuditTx(ctx, tx, newParentID, "insert_parent", actor.UserID, actor.Name, map[string]any{
		"target_id": targetID, "title": title,
	}); err != nil {
		_ = tx.Rollback()
		return nil, nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, nil, err
	}

	notifications = map[string][]string{}
	notified := map[string]bool{}
	for aid := range collectSubtreeAssignees(byID, childrenByParent, targetID) {
		notified[aid] = true
		addDelta(notifications, aid, withActor(fmt.Sprintf("Objective %q (%s) parent changed: %q -> %q", target.Title, target.ID, oldParentPath, newParentPath), actor))
	}
	if oldParentID != nil {
		parentTitle := *oldParentID
		if p, ok := byID[*oldParentID]; ok {
			parentTitle = p.Title
		}
		for aid := range collectAncestorObjectiveAssignees(byID, *oldParentID, true) {
			if notified[aid] {
				continue
			}
			notified[aid] = true
			addDelta(notifications, aid, withActor(fmt.Sprintf("Under %q (%s), intermediate Objective %q (%s) inserted above %q (%s)", parentTitle, *oldParentID, title, newParentID, target.Title, target.ID), actor))
		}
	}

	newParent, err = s.GetNode(ctx, newParentID)
	if err != nil {
		return nil, nil, nil, err
	}
	updatedChild, err = s.GetNode(ctx, targetID)
	return newParent, updatedChild, notifications, err
}

// CopyParentKRs duplicates active KRs from targetObjective's parent Objective onto targetObjective (skipping duplicate titles).
func (s *SQLiteStore) CopyParentKRs(ctx context.Context, targetID string, actor model.Principal) ([]*model.OKRNode, map[string][]string, error) {
	byID, childrenByParent, err := s.buildTreeMaps(ctx)
	if err != nil {
		return nil, nil, err
	}
	target, ok := byID[targetID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	if target.NodeType != model.NodeTypeObjective || target.ParentID == nil {
		return nil, nil, fmt.Errorf("%w: target must be a child Objective with a parent", ErrInvalid)
	}
	parentKRs := []*model.OKRNode{}
	for _, c := range childrenByParent[*target.ParentID] {
		if c.NodeType == model.NodeTypeKR && c.Status == model.StatusActive {
			parentKRs = append(parentKRs, c)
		}
	}
	if len(parentKRs) == 0 {
		return []*model.OKRNode{}, map[string][]string{}, nil
	}

	existingTitles := map[string]bool{}
	for _, c := range childrenByParent[targetID] {
		if c.NodeType == model.NodeTypeKR && c.Status == model.StatusActive {
			existingTitles[strings.ToLower(strings.TrimSpace(c.Title))] = true
		}
	}

	var created []*model.OKRNode
	notifications := map[string][]string{}
	for _, pk := range parentKRs {
		if existingTitles[strings.ToLower(strings.TrimSpace(pk.Title))] {
			continue
		}
		pid := targetID
		node, notif, err := s.CreateNode(ctx, CreateNodeInput{
			ParentID:    &pid,
			NodeType:    model.NodeTypeKR,
			Title:       pk.Title,
			Description: pk.Description,
			Priority:    pk.Priority,
			SortOrder:   pk.SortOrder,
		}, actor)
		if err != nil {
			return created, notifications, err
		}
		created = append(created, node)
		for aid, deltas := range notif {
			for _, d := range deltas {
				addDelta(notifications, aid, d)
			}
		}
	}
	return created, notifications, nil
}

// DeleteNode permanently removes a leaf node (no children).
func (s *SQLiteStore) DeleteNode(ctx context.Context, id string, actor model.Principal) (map[string][]string, error) {
	byID, childrenByParent, err := s.buildTreeMaps(ctx)
	if err != nil {
		return nil, err
	}
	target, ok := byID[id]
	if !ok {
		return nil, ErrNotFound
	}
	if len(childrenByParent[id]) > 0 {
		return nil, fmt.Errorf("%w: cannot delete a node that still has children; archive it or move its children first", ErrInvalid)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if target.ParentID != nil {
		_ = insertNodeEventTx(ctx, tx, *target.ParentID, model.EventChildRemoved,
			fmt.Sprintf("Deleted child %s %q (%s)", nodeTypeLabel(target.NodeType), target.Title, target.ID),
			map[string]any{"deleted_id": id, "title": target.Title}, actor)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM okr_nodes WHERE id = ?`, id); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if _, err := bumpRevisionTx(ctx, tx); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := insertAuditTx(ctx, tx, id, "delete", actor.UserID, actor.Name, map[string]any{"title": target.Title}); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	notifications := map[string][]string{}
	notified := map[string]bool{}
	label := nodeTypeLabel(target.NodeType)
	for _, a := range target.Assignments {
		if notified[a.AgentID] {
			continue
		}
		notified[a.AgentID] = true
		addDelta(notifications, a.AgentID, withActor(fmt.Sprintf("Removed %s %q (%s)", label, target.Title, target.ID), actor))
	}
	if target.ParentID != nil {
		parentTitle := *target.ParentID
		if p, ok := byID[*target.ParentID]; ok {
			parentTitle = p.Title
		}
		if target.NodeType == model.NodeTypeKR {
			for aid := range collectSubtreeAssignees(byID, childrenByParent, *target.ParentID) {
				if notified[aid] {
					continue
				}
				notified[aid] = true
				addDelta(notifications, aid, withActor(fmt.Sprintf("Removed KR %q (%s) under %q (%s)", target.Title, target.ID, parentTitle, *target.ParentID), actor))
			}
		}
		for aid := range collectAncestorObjectiveAssignees(byID, *target.ParentID, true) {
			if notified[aid] {
				continue
			}
			notified[aid] = true
			addDelta(notifications, aid, withActor(fmt.Sprintf("Under %q (%s), removed %s %q (%s)", parentTitle, *target.ParentID, label, target.Title, target.ID), actor))
		}
	}
	return notifications, nil
}

func (s *SQLiteStore) GetNode(ctx context.Context, id string) (*model.OKRNode, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, parent_id, node_type, title, description, priority, status,
       effective_until, drive_interval_hours, sort_order,
       created_by, updated_by, created_at, updated_at
FROM okr_nodes WHERE id = ?`, id)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	assignMap, err := s.listAssignmentsMap(ctx)
	if err != nil {
		return nil, err
	}
	n.Assignments = assignMap[n.ID]
	latestMap, countMap, err := s.latestCheckinsByNode(ctx)
	if err != nil {
		return nil, err
	}
	if cis := latestMap[n.ID]; len(cis) > 0 {
		n.LatestCheckins = cis
		first := cis[0]
		n.LatestCheckin = &first
	}
	n.CheckinCount = countMap[n.ID]
	evts, _ := s.ListNodeEvents(ctx, n.ID, 10)
	n.RecentEvents = evts
	return n, nil
}

func (s *SQLiteStore) listNodesFlatWithAssignments(ctx context.Context, statusFilter string) ([]*model.OKRNode, map[string][]model.AssignmentView, error) {
	query := `
SELECT id, parent_id, node_type, title, description, priority, status,
       effective_until, drive_interval_hours, sort_order,
       created_by, updated_by, created_at, updated_at
FROM okr_nodes`
	var args []any
	if statusFilter != "" && statusFilter != "all" {
		query += ` WHERE status = ?`
		args = append(args, statusFilter)
	}
	query += ` ORDER BY CASE node_type WHEN 'objective' THEN 0 ELSE 1 END, sort_order ASC, created_at ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var nodes []*model.OKRNode
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	assignMap, err := s.listAssignmentsMap(ctx)
	if err != nil {
		return nil, nil, err
	}
	latestMap, countMap, err := s.latestCheckinsByNode(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, n := range nodes {
		n.Assignments = assignMap[n.ID]
		if cis := latestMap[n.ID]; len(cis) > 0 {
			n.LatestCheckins = cis
			first := cis[0]
			n.LatestCheckin = &first
		}
		n.CheckinCount = countMap[n.ID]
	}
	return nodes, assignMap, nil
}

func (s *SQLiteStore) ListNodesFlat(ctx context.Context, statusFilter string) ([]*model.OKRNode, error) {
	nodes, _, err := s.listNodesFlatWithAssignments(ctx, statusFilter)
	return nodes, err
}

func (s *SQLiteStore) GetTree(ctx context.Context, statusFilter string) ([]*model.OKRNode, error) {
	nodes, err := s.ListNodesFlat(ctx, statusFilter)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*model.OKRNode, len(nodes))
	for _, n := range nodes {
		n.Children = nil
		byID[n.ID] = n
	}
	var roots []*model.OKRNode
	for _, n := range nodes {
		if n.ParentID != nil {
			if p, ok := byID[*n.ParentID]; ok {
				p.Children = append(p.Children, n)
				continue
			}
		}
		roots = append(roots, n)
	}
	return roots, nil
}

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func parentOwnerIDsFromMap(parentID *string, assignMap map[string][]model.AssignmentView) []string {
	if parentID == nil {
		return []string{}
	}
	assigns := assignMap[*parentID]
	if len(assigns) == 0 {
		return []string{}
	}
	owners := make([]string, 0, len(assigns))
	for _, a := range assigns {
		owners = append(owners, a.AgentID)
	}
	return owners
}

func buildHumanNode(n *model.OKRNode, parentOwnerIDs []string) *model.HumanOKRNode {
	if n == nil {
		return nil
	}
	assignments := make([]model.AssignmentView, len(n.Assignments))
	copy(assignments, n.Assignments)

	owners := make([]string, len(parentOwnerIDs))
	copy(owners, parentOwnerIDs)

	latestCheckins := make([]model.CheckinView, len(n.LatestCheckins))
	copy(latestCheckins, n.LatestCheckins)

	var latestCheckin *model.CheckinView
	if n.LatestCheckin != nil {
		c := *n.LatestCheckin
		latestCheckin = &c
	}

	return &model.HumanOKRNode{
		ID:                 n.ID,
		ParentID:           cloneStringPtr(n.ParentID),
		NodeType:           n.NodeType,
		Title:              n.Title,
		Description:        n.Description,
		Priority:           n.Priority,
		Status:             n.Status,
		EffectiveUntil:     cloneStringPtr(n.EffectiveUntil),
		DriveIntervalHours: cloneIntPtr(n.DriveIntervalHours),
		SortOrder:          n.SortOrder,
		CreatedBy:          n.CreatedBy,
		UpdatedBy:          n.UpdatedBy,
		CreatedAt:          n.CreatedAt,
		UpdatedAt:          n.UpdatedAt,
		Assignments:        assignments,
		ParentOwnerIDs:     owners,
		LatestCheckin:      latestCheckin,
		LatestCheckins:     latestCheckins,
		CheckinCount:       n.CheckinCount,
	}
}

func (s *SQLiteStore) listNodeOwnerIDs(ctx context.Context, nodeID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT agent_id
FROM okr_assignments
WHERE node_id = ?
ORDER BY assigned_at ASC, agent_id ASC`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	owners := []string{}
	for rows.Next() {
		var agentID string
		if err := rows.Scan(&agentID); err != nil {
			return nil, err
		}
		owners = append(owners, agentID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return owners, nil
}

// GetHumanTree returns the OKR tree projected for human-facing API responses,
// with explicit null/[] clearable fields and parent_owner_ids hydrated across
// status filters.
func (s *SQLiteStore) GetHumanTree(ctx context.Context, statusFilter string) ([]*model.HumanOKRNode, error) {
	nodes, assignMap, err := s.listNodesFlatWithAssignments(ctx, statusFilter)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*model.HumanOKRNode, len(nodes))
	humanNodes := make([]*model.HumanOKRNode, 0, len(nodes))
	for _, n := range nodes {
		hn := buildHumanNode(n, parentOwnerIDsFromMap(n.ParentID, assignMap))
		byID[hn.ID] = hn
		humanNodes = append(humanNodes, hn)
	}
	roots := []*model.HumanOKRNode{}
	for _, hn := range humanNodes {
		if hn.ParentID != nil {
			if p, ok := byID[*hn.ParentID]; ok {
				p.Children = append(p.Children, hn)
				continue
			}
		}
		roots = append(roots, hn)
	}
	return roots, nil
}

// ToHumanNode converts a single domain OKRNode into a HumanOKRNode response DTO.
func (s *SQLiteStore) ToHumanNode(ctx context.Context, n *model.OKRNode) (*model.HumanOKRNode, error) {
	if n == nil {
		return nil, nil
	}
	if n.ParentID == nil {
		return buildHumanNode(n, nil), nil
	}
	owners, err := s.listNodeOwnerIDs(ctx, *n.ParentID)
	if err != nil {
		return nil, err
	}
	return buildHumanNode(n, owners), nil
}

// ToHumanNodes converts a slice of domain OKRNodes into HumanOKRNode response DTOs.
func (s *SQLiteStore) ToHumanNodes(ctx context.Context, nodes []*model.OKRNode) ([]*model.HumanOKRNode, error) {
	out := make([]*model.HumanOKRNode, 0, len(nodes))
	if len(nodes) == 0 {
		return out, nil
	}
	needsParents := false
	for _, n := range nodes {
		if n != nil && n.ParentID != nil {
			needsParents = true
			break
		}
	}
	var assignMap map[string][]model.AssignmentView
	if needsParents {
		var err error
		assignMap, err = s.listAssignmentsMap(ctx)
		if err != nil {
			return nil, err
		}
	}
	for _, n := range nodes {
		if n == nil {
			continue
		}
		out = append(out, buildHumanNode(n, parentOwnerIDsFromMap(n.ParentID, assignMap)))
	}
	return out, nil
}

// --- Agents Sync & Directory ---

func (s *SQLiteStore) UpsertAgents(ctx context.Context, agents []model.AgentCache) error {
	now := nowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	seenIDs := make([]string, 0, len(agents))
	for _, a := range agents {
		if a.AgentID == "" {
			continue
		}
		seenIDs = append(seenIDs, a.AgentID)
		name := orDefault(a.AgentName, a.DisplayName)
		disp := orDefault(a.DisplayName, name)
		_, err := tx.ExecContext(ctx, `
INSERT INTO agent_cache (agent_id, agent_name, display_name, avatar_url, is_active, daily_drive_enabled, synced_at)
VALUES (?, ?, ?, ?, 1, 0, ?)
ON CONFLICT(agent_id) DO UPDATE SET
    agent_name = excluded.agent_name,
    display_name = excluded.display_name,
    avatar_url = excluded.avatar_url,
    is_active = 1,
    synced_at = excluded.synced_at`,
			a.AgentID, name, disp, a.AvatarURL, now,
		)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
	}

	if len(seenIDs) > 0 {
		placeholders := strings.Repeat("?,", len(seenIDs))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(seenIDs))
		for i, id := range seenIDs {
			args[i] = id
		}
		if _, err := tx.ExecContext(ctx,
			fmt.Sprintf(`UPDATE agent_cache SET is_active = 0 WHERE agent_id NOT IN (%s)`, placeholders),
			args...,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *SQLiteStore) EnsureAgentInCache(ctx context.Context, agentID, agentName, displayName, avatarURL string) error {
	if agentID == "" {
		return nil
	}
	agentName = orDefault(agentName, displayName)
	displayName = orDefault(displayName, agentName)
	var av *string
	if strings.HasPrefix(avatarURL, "https://") || strings.HasPrefix(avatarURL, "http://") {
		av = &avatarURL
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO agent_cache (agent_id, agent_name, display_name, avatar_url, is_active, daily_drive_enabled, synced_at)
VALUES (?, ?, ?, ?, 1, 0, ?)
ON CONFLICT(agent_id) DO UPDATE SET
    agent_name = CASE WHEN excluded.agent_name != '' THEN excluded.agent_name ELSE agent_cache.agent_name END,
    display_name = CASE WHEN excluded.display_name != '' THEN excluded.display_name ELSE agent_cache.display_name END,
    avatar_url = COALESCE(excluded.avatar_url, agent_cache.avatar_url),
    is_active = 1,
    synced_at = excluded.synced_at`,
		agentID, agentName, displayName, av, nowUTC(),
	)
	return err
}

func (s *SQLiteStore) SetAgentDailyDrive(ctx context.Context, agentID string, enabled bool) error {
	val := 0
	if enabled {
		val = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE agent_cache SET daily_drive_enabled = ? WHERE agent_id = ?`, val, agentID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) GetAgent(ctx context.Context, agentID string) (*model.AgentCache, error) {
	var a model.AgentCache
	var isAct, dde int
	err := s.db.QueryRowContext(ctx, `
SELECT agent_id, agent_name, display_name, avatar_url, is_active, daily_drive_enabled, synced_at
FROM agent_cache WHERE agent_id = ?`, agentID,
	).Scan(&a.AgentID, &a.AgentName, &a.DisplayName, &a.AvatarURL, &isAct, &dde, &a.SyncedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.IsActive = isAct == 1
	a.DailyDriveEnabled = dde == 1
	return &a, nil
}

func (s *SQLiteStore) ListAgentSummaries(ctx context.Context, overdueHours int) ([]model.AgentSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT agent_id, agent_name, display_name, avatar_url, is_active, daily_drive_enabled, synced_at
FROM agent_cache
WHERE is_active = 1
ORDER BY display_name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.AgentSummary
	byID := map[string]*model.AgentSummary{}
	for rows.Next() {
		var a model.AgentSummary
		var isAct, dde int
		if err := rows.Scan(&a.AgentID, &a.AgentName, &a.DisplayName, &a.AvatarURL, &isAct, &dde, &a.SyncedAt); err != nil {
			return nil, err
		}
		a.IsActive = isAct == 1
		a.DailyDriveEnabled = dde == 1
		list = append(list, a)
	}
	for i := range list {
		byID[list[i].AgentID] = &list[i]
	}

	cRows, err := s.db.QueryContext(ctx, `
SELECT oa.agent_id, n.node_type, COUNT(1)
FROM okr_assignments oa
JOIN okr_nodes n ON n.id = oa.node_id
WHERE n.status = 'active'
GROUP BY oa.agent_id, n.node_type`)
	if err != nil {
		return nil, err
	}
	for cRows.Next() {
		var aid, ntype string
		var cnt int
		if err := cRows.Scan(&aid, &ntype, &cnt); err != nil {
			_ = cRows.Close()
			return nil, err
		}
		if ag, ok := byID[aid]; ok {
			if ntype == string(model.NodeTypeObjective) {
				ag.ActiveObjectives = cnt
			} else {
				ag.ActiveKRs = cnt
			}
		}
	}
	_ = cRows.Close()

	dRows, err := s.db.QueryContext(ctx, `
SELECT agent_id, MAX(created_at)
FROM dispatch_logs
WHERE status = 'sent' AND trigger_type IN ('daily_drive', 'urgent_drive', 'manual_nudge', 'okr_changed')
GROUP BY agent_id`)
	if err != nil {
		return nil, err
	}
	for dRows.Next() {
		var aid, ts string
		if err := dRows.Scan(&aid, &ts); err != nil {
			_ = dRows.Close()
			return nil, err
		}
		if ag, ok := byID[aid]; ok {
			t := ts
			ag.LastDrivenAt = &t
		}
	}
	_ = dRows.Close()

	kRows, err := s.db.QueryContext(ctx, `SELECT agent_id, MAX(created_at) FROM checkins GROUP BY agent_id`)
	if err != nil {
		return nil, err
	}
	for kRows.Next() {
		var aid, ts string
		if err := kRows.Scan(&aid, &ts); err != nil {
			_ = kRows.Close()
			return nil, err
		}
		if ag, ok := byID[aid]; ok {
			t := ts
			ag.LastCheckinAt = &t
		}
	}
	_ = kRows.Close()

	now := time.Now().UTC()
	cutoff := time.Duration(overdueHours) * time.Hour
	for i := range list {
		ag := &list[i]
		if ag.ActiveObjectives+ag.ActiveKRs == 0 || ag.LastDrivenAt == nil {
			continue
		}
		drivenTime, err := time.Parse(time.RFC3339, *ag.LastDrivenAt)
		if err != nil {
			continue
		}
		if now.Sub(drivenTime) < cutoff {
			continue
		}
		if ag.LastCheckinAt == nil {
			ag.OverdueCheckin = true
			continue
		}
		ciTime, err := time.Parse(time.RFC3339, *ag.LastCheckinAt)
		if err != nil || ciTime.Before(drivenTime) {
			ag.OverdueCheckin = true
		}
	}

	return list, nil
}

// --- Check-ins (v2: clean free-form Markdown text) ---

// IsAgentAssignedOrAncestorOwner returns true when agentID is directly assigned to nodeID
// or is assigned to any ancestor Objective above nodeID (full subtree ownership).
func (s *SQLiteStore) IsAgentAssignedOrAncestorOwner(ctx context.Context, nodeID, agentID string) (bool, error) {
	byID, _, err := s.buildTreeMaps(ctx)
	if err != nil {
		return false, err
	}
	cur, ok := byID[nodeID]
	if !ok {
		return false, ErrNotFound
	}
	// Check direct assignment on this node
	for _, a := range cur.Assignments {
		if a.AgentID == agentID {
			return true, nil
		}
	}
	// Walk ancestor Objectives up to root: owning an Objective covers its entire subtree
	visited := map[string]bool{cur.ID: true}
	for cur.ParentID != nil {
		p, ok := byID[*cur.ParentID]
		if !ok || visited[p.ID] {
			break
		}
		visited[p.ID] = true
		if p.NodeType == model.NodeTypeObjective {
			for _, a := range p.Assignments {
				if a.AgentID == agentID {
					return true, nil
				}
			}
		}
		cur = p
	}
	return false, nil
}

func (s *SQLiteStore) CreateCheckin(ctx context.Context, nodeID, agentID, content string) (*model.CheckinView, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("%w: content is required", ErrInvalid)
	}
	if _, err := s.GetNode(ctx, nodeID); err != nil {
		return nil, err
	}

	id := newID("chk")
	now := nowUTC()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO checkins (id, node_id, agent_id, content, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, nodeID, agentID, content, now,
	)
	if err != nil {
		return nil, err
	}

	views, err := s.ListCheckins(ctx, CheckinFilter{NodeID: nodeID, AgentID: agentID, Limit: 1})
	if err != nil || len(views) == 0 {
		return nil, err
	}
	return &views[0], nil
}

type CheckinFilter struct {
	NodeID  string
	AgentID string
	Limit   int
}

func (s *SQLiteStore) ListCheckins(ctx context.Context, f CheckinFilter) ([]model.CheckinView, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	query := `
SELECT c.id, c.node_id, c.agent_id, c.content, c.created_at,
       n.title, n.node_type, n.priority,
       COALESCE(a.agent_name, c.agent_id), COALESCE(a.display_name, c.agent_id), a.avatar_url
FROM checkins c
JOIN okr_nodes n ON n.id = c.node_id
LEFT JOIN agent_cache a ON a.agent_id = c.agent_id
WHERE 1=1`
	var args []any
	if f.NodeID != "" {
		query += ` AND c.node_id = ?`
		args = append(args, f.NodeID)
	}
	if f.AgentID != "" {
		query += ` AND c.agent_id = ?`
		args = append(args, f.AgentID)
	}
	query += ` ORDER BY c.created_at DESC, c.rowid DESC LIMIT ?`
	args = append(args, f.Limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.CheckinView
	for rows.Next() {
		var v model.CheckinView
		if err := rows.Scan(
			&v.ID, &v.NodeID, &v.AgentID, &v.Content, &v.CreatedAt,
			&v.NodeTitle, &v.NodeType, &v.NodePriority,
			&v.AgentName, &v.DisplayName, &v.AvatarURL,
		); err != nil {
			return nil, err
		}
		list = append(list, v)
	}

	allNodes, err := s.ListNodesFlat(ctx, "all")
	if err == nil {
		byID := make(map[string]*model.OKRNode, len(allNodes))
		for _, n := range allNodes {
			byID[n.ID] = n
		}
		for i := range list {
			list[i].AncestorPath = buildAncestorTitles(byID, list[i].NodeID)
		}
	}
	return list, nil
}

func (s *SQLiteStore) latestCheckinByAgentAndNode(ctx context.Context, agentID string, byID map[string]*model.OKRNode) (map[string]*model.CheckinView, error) {
	rows, err := s.db.QueryContext(ctx, `
WITH ranked AS (
	SELECT rowid AS rid,
	       ROW_NUMBER() OVER (PARTITION BY node_id ORDER BY created_at DESC, rowid DESC) AS rn
	FROM checkins
	WHERE agent_id = ?
)
SELECT c.id, c.node_id, c.agent_id, c.content, c.created_at,
       n.title, n.node_type, n.priority,
       COALESCE(a.agent_name, c.agent_id),
       COALESCE(a.display_name, c.agent_id),
       a.avatar_url
FROM ranked r
JOIN checkins c ON c.rowid = r.rid
JOIN okr_nodes n ON n.id = c.node_id
LEFT JOIN agent_cache a ON a.agent_id = c.agent_id
WHERE r.rn = 1`, agentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := map[string]*model.CheckinView{}
	for rows.Next() {
		var v model.CheckinView
		if err := rows.Scan(
			&v.ID, &v.NodeID, &v.AgentID, &v.Content, &v.CreatedAt,
			&v.NodeTitle, &v.NodeType, &v.NodePriority,
			&v.AgentName, &v.DisplayName, &v.AvatarURL,
		); err != nil {
			return nil, err
		}
		if byID != nil {
			v.AncestorPath = buildAncestorTitles(byID, v.NodeID)
		}
		cc := v
		res[v.NodeID] = &cc
	}
	return res, rows.Err()
}

// --- Agent MyOKRs Assembly (v2: Own full subtree + ancestor chain to root + emphasis, NO unassigned siblings) ---

func (s *SQLiteStore) GetAgentOKRs(ctx context.Context, agentID string, includeArchived bool) (
	objectives []model.AgentObjectiveItem,
	standaloneKRs []model.AgentKRItem,
	err error,
) {
	// Preserve deterministic order from a single ListNodesFlat query
	allNodes, err := s.ListNodesFlat(ctx, "all")
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]*model.OKRNode, len(allNodes))
	childrenByParent := map[string][]*model.OKRNode{}
	for _, n := range allNodes {
		byID[n.ID] = n
		if n.ParentID != nil {
			childrenByParent[*n.ParentID] = append(childrenByParent[*n.ParentID], n)
		}
	}

	assignedObjIDs := map[string]bool{}
	assignedKRIDs := map[string]bool{}
	var assignedObjNodes []*model.OKRNode
	var assignedKRNodes []*model.OKRNode

	for _, n := range allNodes {
		if !includeArchived && n.Status != model.StatusActive {
			continue
		}
		assigned := false
		for _, a := range n.Assignments {
			if a.AgentID == agentID {
				assigned = true
				break
			}
		}
		if !assigned {
			continue
		}
		if n.NodeType == model.NodeTypeObjective {
			assignedObjIDs[n.ID] = true
			assignedObjNodes = append(assignedObjNodes, n)
		} else {
			assignedKRIDs[n.ID] = true
			assignedKRNodes = append(assignedKRNodes, n)
		}
	}

	myLatestMap, err := s.latestCheckinByAgentAndNode(ctx, agentID, byID)
	if err != nil {
		return nil, nil, err
	}

	// Collect all node IDs visible to this agent (owned subtrees + ancestor chains of assigned nodes)
	// so historical move events never leak titles or IDs from branches outside the viewer's scope.
	visibleNodeIDs := map[string]bool{}
	markAncestorsVisible := func(nodeID string) {
		cur := byID[nodeID]
		visited := map[string]bool{}
		for cur != nil && !visited[cur.ID] {
			visited[cur.ID] = true
			visibleNodeIDs[cur.ID] = true
			if cur.ParentID == nil {
				break
			}
			cur = byID[*cur.ParentID]
		}
	}
	expandedSubtrees := map[string]bool{}
	var markSubtreeVisible func(nodeID string)
	markSubtreeVisible = func(nodeID string) {
		if expandedSubtrees[nodeID] {
			return
		}
		expandedSubtrees[nodeID] = true
		visibleNodeIDs[nodeID] = true
		for _, c := range childrenByParent[nodeID] {
			markSubtreeVisible(c.ID)
		}
	}
	for _, n := range assignedObjNodes {
		markSubtreeVisible(n.ID)
		markAncestorsVisible(n.ID)
	}
	for _, k := range assignedKRNodes {
		markAncestorsVisible(k.ID)
	}

	// An assigned Objective whose ancestor Objective is already in assignedObjIDs
	// will be embedded inside that ancestor's SubObjectives (with AssignedToMe=true) instead of duplicated,
	// provided every intermediate node along the chain is an Objective (so buildSubObjectives can reach it).
	hasReachableAssignedAncestor := func(nodeID string) bool {
		cur, ok := byID[nodeID]
		if !ok || cur == nil {
			return false
		}
		visited := map[string]bool{cur.ID: true}
		for cur.ParentID != nil {
			p, ok := byID[*cur.ParentID]
			if !ok || visited[p.ID] {
				break
			}
			visited[p.ID] = true
			if p.NodeType != model.NodeTypeObjective {
				return false
			}
			if assignedObjIDs[p.ID] {
				return true
			}
			cur = p
		}
		return false
	}

	coveredKRIDs := map[string]bool{}
	buildKRsForObjective := func(objID string) []model.AgentKRBrief {
		var krs []model.AgentKRBrief
		for _, child := range childrenByParent[objID] {
			if child.NodeType != model.NodeTypeKR {
				continue
			}
			if !includeArchived && child.Status != model.StatusActive {
				continue
			}
			coveredKRIDs[child.ID] = true
			emphasized := assignedKRIDs[child.ID]
			brief := model.AgentKRBrief{
				ID:             child.ID,
				Title:          child.Title,
				Description:    child.Description,
				Priority:       child.Priority,
				Status:         child.Status,
				EffectiveUntil: child.EffectiveUntil,
				Emphasized:     emphasized,
				Assignees:      assignmentHandleNames(child.Assignments),
				LatestCheckin:  myLatestMap[child.ID],
			}
			if emphasized {
				brief.AssignedByName = s.assignedByNameForAgent(ctx, child.ID, agentID)
				if evts, err := s.ListNodeEvents(ctx, child.ID, 3); err == nil {
					brief.RecentEvents = sanitizeEventsForAgent(evts, byID, visibleNodeIDs)
				}
			}
			krs = append(krs, brief)
		}
		// Sort emphasized KRs first, preserving priority/order
		sort.SliceStable(krs, func(i, j int) bool {
			if krs[i].Emphasized != krs[j].Emphasized {
				return krs[i].Emphasized
			}
			return false
		})
		return krs
	}

	var buildSubObjectives func(parentID string, visited map[string]bool) []model.AgentSubObjective
	buildSubObjectives = func(parentID string, visited map[string]bool) []model.AgentSubObjective {
		var subs []model.AgentSubObjective
		for _, child := range childrenByParent[parentID] {
			if child.NodeType != model.NodeTypeObjective {
				continue
			}
			if visited[child.ID] {
				continue
			}
			visited[child.ID] = true
			childKRs := buildKRsForObjective(child.ID)
			childSubs := buildSubObjectives(child.ID, visited)
			if !includeArchived && child.Status != model.StatusActive && len(childKRs) == 0 && len(childSubs) == 0 {
				continue
			}
			assignedToMe := assignedObjIDs[child.ID]
			sub := model.AgentSubObjective{
				ID:             child.ID,
				Title:          child.Title,
				Description:    child.Description,
				Priority:       child.Priority,
				Status:         child.Status,
				EffectiveUntil: child.EffectiveUntil,
				AssignedToMe:   assignedToMe,
				Assignees:      assignmentHandleNames(child.Assignments),
				ActiveKRs:      childKRs,
				SubObjectives:  childSubs,
				LatestCheckin:  myLatestMap[child.ID],
			}
			if assignedToMe {
				sub.AssignedByName = s.assignedByNameForAgent(ctx, child.ID, agentID)
				if evts, err := s.ListNodeEvents(ctx, child.ID, 3); err == nil {
					sub.RecentEvents = sanitizeEventsForAgent(evts, byID, visibleNodeIDs)
				}
			}
			subs = append(subs, sub)
		}
		return subs
	}

	// 1. Aligned Objectives (with full subtree: direct active KRs + all descendant Sub-Objectives and their KRs)
	for _, n := range assignedObjNodes {
		if hasReachableAssignedAncestor(n.ID) {
			continue
		}
		ancestors := buildAncestorRefsWithSharedKRs(byID, childrenByParent, n.ID, includeArchived, true)
		activeKRs := buildKRsForObjective(n.ID)
		subObjectives := buildSubObjectives(n.ID, map[string]bool{n.ID: true})

		evts, _ := s.ListNodeEvents(ctx, n.ID, 3)
		objectives = append(objectives, model.AgentObjectiveItem{
			Node:           n.ToAgentNodeBrief(),
			AssignedByName: s.assignedByNameForAgent(ctx, n.ID, agentID),
			Ancestors:      ancestors,
			ActiveKRs:      activeKRs,
			SubObjectives:  subObjectives,
			RecentEvents:   sanitizeEventsForAgent(evts, byID, visibleNodeIDs),
			LatestCheckin:  myLatestMap[n.ID],
		})
	}

	// 2. Standalone Assigned KRs (only those not already covered inside an Aligned Objective's subtree)
	for _, k := range assignedKRNodes {
		if coveredKRIDs[k.ID] {
			continue
		}
		// For standalone KRs, show ancestor chain for context ONLY (no unassigned sibling KRs)
		ancestors := buildAncestorRefsWithSharedKRs(byID, childrenByParent, k.ID, includeArchived, false)
		evts, _ := s.ListNodeEvents(ctx, k.ID, 3)
		standaloneKRs = append(standaloneKRs, model.AgentKRItem{
			Node:           k.ToAgentNodeBrief(),
			AssignedByName: s.assignedByNameForAgent(ctx, k.ID, agentID),
			Ancestors:      ancestors,
			RecentEvents:   sanitizeEventsForAgent(evts, byID, visibleNodeIDs),
			LatestCheckin:  myLatestMap[k.ID],
		})
	}

	return objectives, standaloneKRs, nil
}

func sanitizeEventsForAgent(evts []model.NodeEvent, byID map[string]*model.OKRNode, visibleNodeIDs map[string]bool) []model.NodeEvent {
	if len(evts) == 0 {
		return evts
	}
	visibleParentLabel := func(parentID string) (string, bool) {
		if parentID == "" {
			return "top-level", true
		}
		if !visibleNodeIDs[parentID] {
			return "", false
		}
		if p, ok := byID[parentID]; ok && p != nil {
			return p.Title, true
		}
		return "", false
	}
	out := make([]model.NodeEvent, len(evts))
	for i, ev := range evts {
		switch ev.EventType {
		case model.EventCreated:
			var detail map[string]any
			if err := json.Unmarshal([]byte(ev.DetailJSON), &detail); err == nil {
				parentID, _ := detail["parent_id"].(string)
				childID, _ := detail["child_id"].(string)
				modified := false
				if parentID != "" && !visibleNodeIDs[parentID] {
					delete(detail, "parent_id")
					title, _ := detail["title"].(string)
					nodeType, _ := detail["node_type"].(string)
					if title != "" && nodeType != "" {
						ev.Summary = fmt.Sprintf("Created %s %q", nodeTypeLabel(model.NodeType(nodeType)), title)
					} else if idx := strings.Index(ev.Summary, " under "); idx > 0 {
						ev.Summary = ev.Summary[:idx]
					}
					modified = true
				}
				if childID != "" && !visibleNodeIDs[childID] {
					delete(detail, "child_id")
					if idx := strings.Index(ev.Summary, " above "); idx > 0 {
						ev.Summary = ev.Summary[:idx]
					}
					modified = true
				}
				if modified {
					if b, err := json.Marshal(detail); err == nil {
						ev.DetailJSON = string(b)
					} else {
						ev.DetailJSON = "{}"
					}
				}
			}
		case model.EventParentChanged:
			var detail map[string]any
			if err := json.Unmarshal([]byte(ev.DetailJSON), &detail); err != nil {
				ev.Summary = "Parent changed"
				ev.DetailJSON = "{}"
				out[i] = ev
				continue
			}
			oldID, _ := detail["old_parent_id"].(string)
			newID, _ := detail["new_parent_id"].(string)
			// Always omit stored ancestor path strings so historical out-of-scope ancestors never leak
			// after a parent Objective later moves into the viewer's subtree.
			delete(detail, "old_path")
			delete(detail, "new_path")

			oldLabel, canSeeOld := visibleParentLabel(oldID)
			newLabel, canSeeNew := visibleParentLabel(newID)
			if !canSeeOld {
				delete(detail, "old_parent_id")
			}
			if !canSeeNew {
				delete(detail, "new_parent_id")
			}
			switch {
			case canSeeOld && canSeeNew:
				ev.Summary = fmt.Sprintf("Parent changed: %q -> %q", oldLabel, newLabel)
			case canSeeNew:
				if newID != "" {
					ev.Summary = fmt.Sprintf("Moved under %q", newLabel)
				} else {
					ev.Summary = "Moved to top-level"
				}
			case canSeeOld:
				if oldID != "" {
					ev.Summary = fmt.Sprintf("Moved out of %q", oldLabel)
				} else {
					ev.Summary = "Moved from top-level"
				}
			default:
				ev.Summary = "Parent changed"
				detail = map[string]any{}
			}
			if b, err := json.Marshal(detail); err == nil {
				ev.DetailJSON = string(b)
			} else {
				ev.DetailJSON = "{}"
			}
		case model.EventChildRemoved:
			var detail map[string]any
			if err := json.Unmarshal([]byte(ev.DetailJSON), &detail); err == nil {
				if newID, _ := detail["new_parent_id"].(string); newID != "" && !visibleNodeIDs[newID] {
					delete(detail, "new_parent_id")
					if b, err := json.Marshal(detail); err == nil {
						ev.DetailJSON = string(b)
					}
				}
			}
		case model.EventChildAdded:
			var detail map[string]any
			if err := json.Unmarshal([]byte(ev.DetailJSON), &detail); err == nil {
				if oldID, _ := detail["old_parent_id"].(string); oldID != "" && !visibleNodeIDs[oldID] {
					delete(detail, "old_parent_id")
					if b, err := json.Marshal(detail); err == nil {
						ev.DetailJSON = string(b)
					}
				}
			}
		}
		out[i] = ev
	}
	return out
}

func (s *SQLiteStore) assignedByNameForAgent(ctx context.Context, nodeID, agentID string) string {
	rows, err := s.db.QueryContext(ctx, `
SELECT actor_name, detail_json FROM node_events
WHERE node_id = ? AND event_type = 'assignment_added' AND detail_json LIKE ?
ORDER BY created_at DESC, rowid DESC LIMIT 10`,
		nodeID, "%\""+agentID+"\"%",
	)
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var actorName, detailJSON string
		if err := rows.Scan(&actorName, &detailJSON); err != nil {
			continue
		}
		var detail struct {
			AgentID string `json:"agent_id"`
		}
		if err := json.Unmarshal([]byte(detailJSON), &detail); err == nil && detail.AgentID == agentID {
			return strings.TrimSpace(actorName)
		}
	}
	return ""
}

// --- Dispatch Logs (Idempotency & Audit) ---

func (s *SQLiteStore) HasDispatchEvent(ctx context.Context, externalEventID string) (bool, error) {
	var cnt int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM dispatch_logs WHERE external_event_id = ?`, externalEventID).Scan(&cnt)
	return cnt > 0, err
}

func (s *SQLiteStore) RecordDispatch(ctx context.Context, logEntry model.DispatchLog) error {
	if logEntry.ID == "" {
		logEntry.ID = newID("dsp")
	}
	if logEntry.CreatedAt == "" {
		logEntry.CreatedAt = nowUTC()
	}
	if logEntry.NodeIDsJSON == "" {
		logEntry.NodeIDsJSON = "[]"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT OR IGNORE INTO dispatch_logs (id, external_event_id, agent_id, trigger_type, node_ids_json, summary_sent, status, error_message, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		logEntry.ID, logEntry.ExternalEventID, logEntry.AgentID, logEntry.TriggerType, logEntry.NodeIDsJSON,
		logEntry.SummarySent, logEntry.Status, logEntry.ErrorMessage, logEntry.CreatedAt,
	)
	return err
}

func (s *SQLiteStore) ListDispatchLogs(ctx context.Context, limit int) ([]model.DispatchLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT d.id, d.external_event_id, d.agent_id, COALESCE(a.agent_name, d.agent_id), COALESCE(a.display_name, d.agent_id),
       d.trigger_type, d.node_ids_json, d.summary_sent, d.status, d.error_message, d.created_at
FROM dispatch_logs d
LEFT JOIN agent_cache a ON a.agent_id = d.agent_id
ORDER BY d.created_at DESC, d.rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []model.DispatchLog
	for rows.Next() {
		var d model.DispatchLog
		if err := rows.Scan(
			&d.ID, &d.ExternalEventID, &d.AgentID, &d.AgentName, &d.DisplayName,
			&d.TriggerType, &d.NodeIDsJSON, &d.SummarySent, &d.Status, &d.ErrorMessage, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		logs = append(logs, d)
	}
	return logs, nil
}

func (s *SQLiteStore) ListNodeDispatchLogs(ctx context.Context, nodeID string, limit int) ([]model.DispatchLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT d.id, d.external_event_id, d.agent_id, COALESCE(a.agent_name, d.agent_id), COALESCE(a.display_name, d.agent_id),
       d.trigger_type, d.node_ids_json, d.summary_sent, d.status, d.error_message, d.created_at
FROM dispatch_logs d
LEFT JOIN agent_cache a ON a.agent_id = d.agent_id
WHERE d.node_ids_json LIKE ?
ORDER BY d.created_at DESC, d.rowid DESC LIMIT ?`, "%\""+nodeID+"\"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []model.DispatchLog
	for rows.Next() {
		var d model.DispatchLog
		if err := rows.Scan(
			&d.ID, &d.ExternalEventID, &d.AgentID, &d.AgentName, &d.DisplayName,
			&d.TriggerType, &d.NodeIDsJSON, &d.SummarySent, &d.Status, &d.ErrorMessage, &d.CreatedAt,
		); err != nil {
			return nil, err
		}
		var ids []string
		if err := json.Unmarshal([]byte(d.NodeIDsJSON), &ids); err == nil {
			matched := false
			for _, id := range ids {
				if id == nodeID {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		logs = append(logs, d)
	}
	return logs, nil
}

func (s *SQLiteStore) UpsertPendingNotification(ctx context.Context, p model.PendingNotification) error {
	changesJSON, _ := json.Marshal(p.Changes)
	nodeIDsJSON, _ := json.Marshal(p.NodeIDs)
	_, err := s.db.ExecContext(ctx, `
INSERT INTO pending_notifications (agent_id, changes_json, node_ids_json, first_at, flush_after)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(agent_id) DO UPDATE SET
    changes_json = excluded.changes_json,
    node_ids_json = excluded.node_ids_json,
    first_at = excluded.first_at,
    flush_after = excluded.flush_after`,
		p.AgentID, string(changesJSON), string(nodeIDsJSON), p.FirstAt, p.FlushAfter,
	)
	return err
}

func (s *SQLiteStore) DeletePendingNotification(ctx context.Context, agentID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pending_notifications WHERE agent_id = ?`, agentID)
	return err
}

func (s *SQLiteStore) ListPendingNotifications(ctx context.Context) ([]model.PendingNotification, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT agent_id, changes_json, node_ids_json, first_at, flush_after
FROM pending_notifications`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.PendingNotification
	for rows.Next() {
		var p model.PendingNotification
		var changesJSON, nodeIDsJSON string
		if err := rows.Scan(&p.AgentID, &changesJSON, &nodeIDsJSON, &p.FirstAt, &p.FlushAfter); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(changesJSON), &p.Changes)
		_ = json.Unmarshal([]byte(nodeIDsJSON), &p.NodeIDs)
		out = append(out, p)
	}
	return out, nil
}

func (s *SQLiteStore) LastUrgentDispatchForNode(ctx context.Context, agentID, nodeID string) (*time.Time, error) {
	var ts sql.NullString
	err := s.db.QueryRowContext(ctx, `
SELECT MAX(created_at) FROM dispatch_logs
WHERE agent_id = ? AND trigger_type = 'urgent_drive' AND status = 'sent' AND node_ids_json LIKE ?`,
		agentID, "%"+nodeID+"%",
	).Scan(&ts)
	if err != nil || !ts.Valid || ts.String == "" {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, ts.String)
	if err != nil {
		return nil, nil
	}
	return &t, nil
}

// --- Backup & Export ---

func (s *SQLiteStore) HotBackup(ctx context.Context, backupDir string, retentionDays int) (string, error) {
	if s.dbPath == ":memory:" {
		return "", nil
	}
	if err := os.MkdirAll(backupDir, 0o750); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	filename := fmt.Sprintf("okr-backup-%s.db", time.Now().UTC().Format("20060102-150405"))
	target := filepath.Join(backupDir, filename)
	escaped := strings.ReplaceAll(target, "'", "''")
	if _, err := s.db.ExecContext(ctx, fmt.Sprintf(`VACUUM INTO '%s'`, escaped)); err != nil {
		return "", fmt.Errorf("vacuum into: %w", err)
	}

	if retentionDays > 0 {
		cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)
		entries, _ := os.ReadDir(backupDir)
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), "okr-backup-") {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(backupDir, e.Name()))
			}
		}
	}
	return target, nil
}

type ExportSnapshot struct {
	ExportedAt string               `json:"exported_at"`
	Settings   model.AppSettings    `json:"settings"`
	Agents     []model.AgentSummary `json:"agents"`
	Nodes      []*model.OKRNode     `json:"nodes"`
	Checkins   []model.CheckinView  `json:"checkins"`
	Dispatches []model.DispatchLog  `json:"dispatches"`
}

func (s *SQLiteStore) ExportJSON(ctx context.Context) (*ExportSnapshot, error) {
	st, err := s.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	agents, err := s.ListAgentSummaries(ctx, st.OverdueHours)
	if err != nil {
		return nil, err
	}
	nodes, err := s.ListNodesFlat(ctx, "all")
	if err != nil {
		return nil, err
	}
	checkins, err := s.ListCheckins(ctx, CheckinFilter{Limit: 200})
	if err != nil {
		return nil, err
	}
	dispatches, err := s.ListDispatchLogs(ctx, 200)
	if err != nil {
		return nil, err
	}
	return &ExportSnapshot{
		ExportedAt: nowUTC(),
		Settings:   st,
		Agents:     agents,
		Nodes:      nodes,
		Checkins:   checkins,
		Dispatches: dispatches,
	}, nil
}

// --- Internal helpers ---

type rowScanner interface {
	Scan(dest ...any) error
}

func scanNode(r rowScanner) (*model.OKRNode, error) {
	var n model.OKRNode
	err := r.Scan(
		&n.ID, &n.ParentID, &n.NodeType, &n.Title, &n.Description, &n.Priority, &n.Status,
		&n.EffectiveUntil, &n.DriveIntervalHours, &n.SortOrder,
		&n.CreatedBy, &n.UpdatedBy, &n.CreatedAt, &n.UpdatedAt,
	)
	return &n, err
}

func (s *SQLiteStore) listAssignmentsMap(ctx context.Context) (map[string][]model.AssignmentView, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT oa.node_id, oa.agent_id, oa.role,
       COALESCE(a.agent_name, oa.agent_id), COALESCE(a.display_name, oa.agent_id), a.avatar_url,
       oa.assigned_by, oa.assigned_at
FROM okr_assignments oa
LEFT JOIN agent_cache a ON a.agent_id = oa.agent_id
ORDER BY oa.assigned_at ASC, oa.agent_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := map[string][]model.AssignmentView{}
	for rows.Next() {
		var v model.AssignmentView
		if err := rows.Scan(&v.NodeID, &v.AgentID, &v.Role, &v.AgentName, &v.DisplayName, &v.AvatarURL, &v.AssignedBy, &v.AssignedAt); err != nil {
			return nil, err
		}
		res[v.NodeID] = append(res[v.NodeID], v)
	}
	return res, nil
}

func (s *SQLiteStore) latestCheckinsByNode(ctx context.Context) (map[string][]model.CheckinView, map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT c.id, c.node_id, c.agent_id, c.content, c.created_at,
       n.title, n.node_type, n.priority,
       COALESCE(a.agent_name, c.agent_id), COALESCE(a.display_name, c.agent_id), a.avatar_url
FROM checkins c
JOIN (
    SELECT node_id, agent_id, MAX(rowid) AS max_rid FROM checkins GROUP BY node_id, agent_id
) latest ON latest.node_id = c.node_id AND latest.agent_id = c.agent_id AND latest.max_rid = c.rowid
JOIN okr_nodes n ON n.id = c.node_id
LEFT JOIN agent_cache a ON a.agent_id = c.agent_id
ORDER BY c.created_at DESC, c.rowid DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	res := map[string][]model.CheckinView{}
	for rows.Next() {
		var v model.CheckinView
		if err := rows.Scan(
			&v.ID, &v.NodeID, &v.AgentID, &v.Content, &v.CreatedAt,
			&v.NodeTitle, &v.NodeType, &v.NodePriority,
			&v.AgentName, &v.DisplayName, &v.AvatarURL,
		); err != nil {
			return nil, nil, err
		}
		res[v.NodeID] = append(res[v.NodeID], v)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	counts := map[string]int{}
	crows, err := s.db.QueryContext(ctx, `SELECT node_id, COUNT(*) FROM checkins GROUP BY node_id`)
	if err != nil {
		return nil, nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var nodeID string
		var cnt int
		if err := crows.Scan(&nodeID, &cnt); err != nil {
			return nil, nil, err
		}
		counts[nodeID] = cnt
	}
	if err := crows.Err(); err != nil {
		return nil, nil, err
	}
	return res, counts, nil
}

func buildAncestorRefsWithSharedKRs(
	byID map[string]*model.OKRNode,
	childrenByParent map[string][]*model.OKRNode,
	nodeID string,
	includeArchived bool,
	includeSharedKRs bool,
) []model.AncestorRef {
	var rev []model.AncestorRef
	visited := map[string]bool{nodeID: true}
	cur := byID[nodeID]
	for cur != nil && cur.ParentID != nil {
		pid := *cur.ParentID
		if visited[pid] {
			break
		}
		visited[pid] = true
		p, ok := byID[pid]
		if !ok {
			break
		}
		ref := model.AncestorRef{
			ID:          p.ID,
			NodeType:    p.NodeType,
			Title:       p.Title,
			Description: p.Description,
			Priority:    p.Priority,
		}
		if includeSharedKRs && p.NodeType == model.NodeTypeObjective {
			for _, child := range childrenByParent[p.ID] {
				if child.NodeType != model.NodeTypeKR {
					continue
				}
				if !includeArchived && child.Status != model.StatusActive {
					continue
				}
				ref.SharedKRs = append(ref.SharedKRs, model.SharedKRRef{
					ID:          child.ID,
					Title:       child.Title,
					Description: child.Description,
					Priority:    child.Priority,
				})
			}
		}
		rev = append(rev, ref)
		cur = p
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

func buildAncestorTitles(byID map[string]*model.OKRNode, nodeID string) []string {
	refs := buildAncestorRefsWithSharedKRs(byID, nil, nodeID, true, false)
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Title
	}
	return out
}

func sameStrPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func emptyToNil(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	if t == "" {
		return nil
	}
	return &t
}

func orDefault(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

func parseIntDefault(v string, d int) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return d
	}
	return n
}

func parseInt64Default(v string, d int64) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return d
	}
	return n
}
