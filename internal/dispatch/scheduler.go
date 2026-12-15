package dispatch

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/raftclient"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
)

type pendingAgentChange struct {
	AgentID    string
	Changes    []string
	NodeIDs    map[string]bool
	FirstAt    time.Time
	FlushAfter time.Time
}

type PendingSummary struct {
	PendingAgents    int   `json:"pending_agents"`
	PendingChanges   int   `json:"pending_changes"`
	SecondsRemaining int64 `json:"seconds_remaining"`
}

type Scheduler struct {
	cfg     config.Config
	store   *store.SQLiteStore
	sender  raftclient.EventSender
	nowFunc func() time.Time

	mu             sync.Mutex
	pending        map[string]*pendingAgentChange
	lastBackupDate string
	lastAgentSync  time.Time
}

func NewScheduler(cfg config.Config, st *store.SQLiteStore, sender raftclient.EventSender) *Scheduler {
	s := &Scheduler{
		cfg:     cfg,
		store:   st,
		sender:  sender,
		nowFunc: func() time.Time { return time.Now().UTC() },
		pending: map[string]*pendingAgentChange{},
	}
	s.loadPersistedPending(context.Background())
	return s
}

func (s *Scheduler) loadPersistedPending(ctx context.Context) {
	if s.store == nil {
		return
	}
	rows, err := s.store.ListPendingNotifications(ctx)
	if err != nil {
		log.Printf("dispatch: load pending notifications failed: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		if r.AgentID == "" || len(r.Changes) == 0 {
			continue
		}
		firstAt, err := time.Parse(time.RFC3339Nano, r.FirstAt)
		if err != nil {
			firstAt, _ = time.Parse(time.RFC3339, r.FirstAt)
		}
		flushAfter, err := time.Parse(time.RFC3339Nano, r.FlushAfter)
		if err != nil {
			flushAfter, _ = time.Parse(time.RFC3339, r.FlushAfter)
		}
		nodeIDs := map[string]bool{}
		for _, nid := range r.NodeIDs {
			if nid != "" {
				nodeIDs[nid] = true
			}
		}
		s.pending[r.AgentID] = &pendingAgentChange{
			AgentID:    r.AgentID,
			Changes:    r.Changes,
			NodeIDs:    nodeIDs,
			FirstAt:    firstAt,
			FlushAfter: flushAfter,
		}
	}
	if len(s.pending) > 0 {
		log.Printf("dispatch: restored %d pending notification(s) from sqlite", len(s.pending))
	}
}

func (s *Scheduler) Start(ctx context.Context) {
	// Sync Raft agents immediately on startup so the UI has the full roster without manual refresh.
	s.runAgentSync(ctx)
	// Flush any persisted notifications that became due while the service was restarting.
	s.flushDueChanges(ctx)

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Tick(ctx)
		}
	}
}

func (s *Scheduler) Tick(ctx context.Context) {
	s.runAgentSync(ctx)
	s.flushDueChanges(ctx)
	s.runScheduledDrives(ctx)
	s.runDailyBackup(ctx)
}

// QueueNotifications batches per-agent structured delta lines within the debounce window.
func (s *Scheduler) QueueNotifications(ctx context.Context, perAgentDeltas map[string][]string, nodeID string) {
	if len(perAgentDeltas) == 0 {
		return
	}
	st, err := s.store.GetSettings(ctx)
	debounce := 60
	if err == nil {
		debounce = st.DebounceSeconds
	}
	now := s.nowFunc()
	flushAt := now.Add(time.Duration(debounce) * time.Second)

	var toPersist []model.PendingNotification
	s.mu.Lock()
	for aid, deltas := range perAgentDeltas {
		if aid == "" || len(deltas) == 0 {
			continue
		}
		p, ok := s.pending[aid]
		if !ok {
			p = &pendingAgentChange{
				AgentID: aid,
				NodeIDs: map[string]bool{},
				FirstAt: now,
			}
			s.pending[aid] = p
		}
		for _, d := range deltas {
			d = strings.TrimSpace(d)
			if d != "" {
				p.Changes = append(p.Changes, d)
			}
		}
		if nodeID != "" {
			p.NodeIDs[nodeID] = true
		}
		p.FlushAfter = flushAt
		nodeIDs := make([]string, 0, len(p.NodeIDs))
		for nid := range p.NodeIDs {
			nodeIDs = append(nodeIDs, nid)
		}
		changesCopy := append([]string(nil), p.Changes...)
		toPersist = append(toPersist, model.PendingNotification{
			AgentID:    p.AgentID,
			Changes:    changesCopy,
			NodeIDs:    nodeIDs,
			FirstAt:    p.FirstAt.UTC().Format(time.RFC3339Nano),
			FlushAfter: p.FlushAfter.UTC().Format(time.RFC3339Nano),
		})
	}
	s.mu.Unlock()

	if s.store != nil {
		for _, pn := range toPersist {
			if err := s.store.UpsertPendingNotification(ctx, pn); err != nil {
				log.Printf("dispatch: persist pending notification for %s failed: %v", pn.AgentID, err)
			}
		}
	}
}

func (s *Scheduler) QueueChange(ctx context.Context, agentIDs []string, nodeID, description string) {
	m := map[string][]string{}
	for _, aid := range agentIDs {
		if aid != "" {
			m[aid] = []string{description}
		}
	}
	s.QueueNotifications(ctx, m, nodeID)
}

func (s *Scheduler) PendingStatus() PendingSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.pending) == 0 {
		return PendingSummary{}
	}
	now := s.nowFunc()
	var totalChanges int
	var maxRem int64
	for _, p := range s.pending {
		totalChanges += len(p.Changes)
		rem := int64(p.FlushAfter.Sub(now).Seconds())
		if rem < 0 {
			rem = 0
		}
		if rem > maxRem {
			maxRem = rem
		}
	}
	return PendingSummary{
		PendingAgents:    len(s.pending),
		PendingChanges:   totalChanges,
		SecondsRemaining: maxRem,
	}
}

func (s *Scheduler) PendingForNode(ctx context.Context, nodeID string) []model.NodePendingDispatch {
	s.mu.Lock()
	type snap struct {
		agentID string
		changes int
		rem     int64
	}
	now := s.nowFunc()
	var snaps []snap
	for _, p := range s.pending {
		if !p.NodeIDs[nodeID] {
			continue
		}
		rem := int64(p.FlushAfter.Sub(now).Seconds())
		if rem < 0 {
			rem = 0
		}
		snaps = append(snaps, snap{
			agentID: p.AgentID,
			changes: len(p.Changes),
			rem:     rem,
		})
	}
	s.mu.Unlock()

	out := make([]model.NodePendingDispatch, 0, len(snaps))
	for _, sn := range snaps {
		name := sn.agentID
		if s.store != nil {
			if ag, err := s.store.GetAgent(ctx, sn.agentID); err == nil && ag != nil && ag.AgentName != "" {
				name = ag.AgentName
			}
		}
		out = append(out, model.NodePendingDispatch{
			AgentID:          sn.agentID,
			AgentName:        name,
			ChangeCount:      sn.changes,
			SecondsRemaining: sn.rem,
		})
	}
	return out
}

func (s *Scheduler) FlushNow(ctx context.Context) int {
	s.mu.Lock()
	due := make([]*pendingAgentChange, 0, len(s.pending))
	for k, p := range s.pending {
		due = append(due, p)
		delete(s.pending, k)
	}
	s.mu.Unlock()

	for _, p := range due {
		if s.store != nil {
			_ = s.store.DeletePendingNotification(ctx, p.AgentID)
		}
		s.sendChangeEvent(ctx, p)
	}
	return len(due)
}

func (s *Scheduler) flushDueChanges(ctx context.Context) {
	now := s.nowFunc()
	s.mu.Lock()
	var due []*pendingAgentChange
	for k, p := range s.pending {
		if !now.Before(p.FlushAfter) {
			due = append(due, p)
			delete(s.pending, k)
		}
	}
	s.mu.Unlock()

	for _, p := range due {
		if s.store != nil {
			_ = s.store.DeletePendingNotification(ctx, p.AgentID)
		}
		s.sendChangeEvent(ctx, p)
	}
}

func (s *Scheduler) sendChangeEvent(ctx context.Context, p *pendingAgentChange) {
	st, err := s.store.GetSettings(ctx)
	if err != nil {
		log.Printf("dispatch: load settings failed: %v", err)
		return
	}
	agent, err := s.store.GetAgent(ctx, p.AgentID)
	if err != nil {
		log.Printf("dispatch: agent %s not in cache, skipping change push: %v", p.AgentID, err)
		return
	}

	objs, krs, _ := s.store.GetAgentOKRs(ctx, p.AgentID, false)
	hasActive := len(objs) > 0 || len(krs) > 0

	summary := FormatChangeSummary(p.Changes, hasActive, s.serviceKey())
	extID := fmt.Sprintf("okr-changed:%s:rev-%d:%d", p.AgentID, st.OKRRevision, s.nowFunc().UnixNano())
	nodeIDs := make([]string, 0, len(p.NodeIDs))
	for nid := range p.NodeIDs {
		nodeIDs = append(nodeIDs, nid)
	}
	_ = s.deliverAndLog(ctx, st, agent, "okr_changed", nodeIDs, summary, extID)
}

// NudgeAgent triggers an immediate manual check-in reminder for one agent.
func (s *Scheduler) NudgeAgent(ctx context.Context, agentID string) error {
	st, err := s.store.GetSettings(ctx)
	if err != nil {
		return err
	}
	agent, err := s.store.GetAgent(ctx, agentID)
	if err != nil {
		return err
	}
	objs, krs, err := s.store.GetAgentOKRs(ctx, agentID, false)
	if err != nil {
		return err
	}
	if len(objs) == 0 && len(krs) == 0 {
		return fmt.Errorf("agent %s has no active OKRs assigned", agent.AgentName)
	}
	dateLabel := s.nowFunc().Format("2006-01-02")
	summary := FormatPeriodicCheckinSummary(dateLabel, objs, krs, s.serviceKey())
	extID := fmt.Sprintf("okr-nudge:%s:%d", agentID, s.nowFunc().UnixNano())
	nodeIDs := collectNodeIDs(objs, krs)
	return s.deliverAndLog(ctx, st, agent, "manual_nudge", nodeIDs, summary, extID)
}

func (s *Scheduler) runScheduledDrives(ctx context.Context) {
	st, err := s.store.GetSettings(ctx)
	if err != nil {
		return
	}

	loc, err := time.LoadLocation(st.Timezone)
	if err != nil {
		loc = time.UTC
	}
	localNow := s.nowFunc().In(loc)

	// 1. Periodic Check-in Drive (Default OFF globally; per-agent toggle allows pilot opt-in)
	targetH, targetM := parseHHMM(st.DailyDriveTime, 9, 30)
	pastDailyTime := localNow.Hour() > targetH || (localNow.Hour() == targetH && localNow.Minute() >= targetM)
	if pastDailyTime {
		agents, err := s.store.ListAgentSummaries(ctx, st.OverdueHours)
		if err == nil {
			dateStr := localNow.Format("2006-01-02")
			for _, ag := range agents {
				if ag.ActiveObjectives+ag.ActiveKRs == 0 {
					continue
				}
				if !st.DailyDriveEnabled && !ag.DailyDriveEnabled {
					continue
				}
				extID := fmt.Sprintf("okr-daily:%s:%s", ag.AgentID, dateStr)
				already, err := s.store.HasDispatchEvent(ctx, extID)
				if err != nil || already {
					continue
				}
				objs, krs, err := s.store.GetAgentOKRs(ctx, ag.AgentID, false)
				if err != nil || (len(objs) == 0 && len(krs) == 0) {
					continue
				}
				summary := FormatPeriodicCheckinSummary(dateStr, objs, krs, s.serviceKey())
				ac := ag.AgentCache
				_ = s.deliverAndLog(ctx, st, &ac, "daily_drive", collectNodeIDs(objs, krs), summary, extID)
			}
		}
	}

	// 2. Per-node Urgent Drive Override (drive_interval_hours > 0)
	inQuiet := isInQuietHours(localNow, st.QuietHoursStart, st.QuietHoursEnd)
	nodes, err := s.store.ListNodesFlat(ctx, string(model.StatusActive))
	if err != nil {
		return
	}
	for _, n := range nodes {
		if n.DriveIntervalHours == nil || *n.DriveIntervalHours <= 0 {
			continue
		}
		if inQuiet && n.Priority != model.PriorityP0 {
			continue
		}
		interval := time.Duration(*n.DriveIntervalHours) * time.Hour
		for _, a := range n.Assignments {
			last, err := s.store.LastUrgentDispatchForNode(ctx, a.AgentID, n.ID)
			if err != nil {
				continue
			}
			if last != nil && s.nowFunc().Sub(*last) < interval {
				continue
			}
			ag, err := s.store.GetAgent(ctx, a.AgentID)
			if err != nil {
				continue
			}
			if !st.DailyDriveEnabled && !ag.DailyDriveEnabled {
				continue
			}
			objs, krs, err := s.store.GetAgentOKRs(ctx, a.AgentID, false)
			if err != nil {
				continue
			}
			uObjs, uKRs := findAssignedUrgentTargets(objs, krs, n.ID)
			if len(uObjs) == 0 && len(uKRs) == 0 {
				continue
			}
			bucket := s.nowFunc().Unix() / int64(interval.Seconds())
			extID := fmt.Sprintf("okr-urgent:%s:%s:%d", a.AgentID, n.ID, bucket)
			if already, _ := s.store.HasDispatchEvent(ctx, extID); already {
				continue
			}
			summary := FormatPeriodicCheckinSummary("Urgent "+localNow.Format("2006-01-02 15:04"), uObjs, uKRs, s.serviceKey())
			_ = s.deliverAndLog(ctx, st, ag, "urgent_drive", []string{n.ID}, summary, extID)
		}
	}
}

const (
	agentSyncInterval      = 15 * time.Minute
	agentSyncRetryInterval = 1 * time.Minute
)

// TriggerAgentSync forces an immediate Raft agent roster sync (e.g. right after first login binds server_id).
func (s *Scheduler) TriggerAgentSync(ctx context.Context) {
	s.mu.Lock()
	s.lastAgentSync = time.Time{}
	s.mu.Unlock()
	s.runAgentSync(ctx)
}

func (s *Scheduler) runAgentSync(ctx context.Context) {
	if s.sender == nil {
		return
	}
	st, _ := s.store.GetSettings(ctx)
	serverID := st.ServerID
	if serverID == "" {
		return
	}
	now := s.nowFunc()
	s.mu.Lock()
	if !s.lastAgentSync.IsZero() && now.Before(s.lastAgentSync) {
		s.mu.Unlock()
		return
	}
	// Reserve the next slot before network I/O so concurrent ticks don't overlap.
	s.lastAgentSync = now.Add(agentSyncInterval)
	s.mu.Unlock()

	syncCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	agents, err := s.sender.ListInstallationAgents(syncCtx, serverID)
	if err != nil {
		log.Printf("agent-sync: failed: %v", err)
		s.mu.Lock()
		s.lastAgentSync = now.Add(agentSyncRetryInterval)
		s.mu.Unlock()
		return
	}
	if len(agents) == 0 {
		return
	}
	if err := s.store.UpsertAgents(ctx, agents); err != nil {
		log.Printf("agent-sync: upsert failed: %v", err)
		s.mu.Lock()
		s.lastAgentSync = now.Add(agentSyncRetryInterval)
		s.mu.Unlock()
		return
	}
	log.Printf("agent-sync: synced %d active agents from Raft", len(agents))
}

func (s *Scheduler) runDailyBackup(ctx context.Context) {
	if s.cfg.BackupDir == "" {
		return
	}
	today := s.nowFunc().Format("2006-01-02")
	s.mu.Lock()
	if s.lastBackupDate == today {
		s.mu.Unlock()
		return
	}
	s.lastBackupDate = today
	s.mu.Unlock()

	st, err := s.store.GetSettings(ctx)
	retention := 30
	if err == nil && st.BackupRetentionDays > 0 {
		retention = st.BackupRetentionDays
	}
	if path, err := s.store.HotBackup(ctx, s.cfg.BackupDir, retention); err != nil {
		log.Printf("backup: failed: %v", err)
	} else if path != "" {
		log.Printf("backup: created hot snapshot %s", path)
	}
}

func (s *Scheduler) deliverAndLog(
	ctx context.Context,
	st model.AppSettings,
	agent *model.AgentCache,
	triggerType string,
	nodeIDs []string,
	summary string,
	externalEventID string,
) error {
	idsJSON, _ := json.Marshal(nodeIDs)
	serverSlug := st.ServerSlug
	serverID := st.ServerID

	var sendErr error
	if s.sender == nil {
		sendErr = fmt.Errorf("event sender not initialized")
	} else {
		sendErr = s.sender.SendAgentEvent(ctx, serverSlug, serverID, agent.AgentName, "event", summary, externalEventID)
	}

	logEntry := model.DispatchLog{
		ExternalEventID: externalEventID,
		AgentID:         agent.AgentID,
		TriggerType:     triggerType,
		NodeIDsJSON:     string(idsJSON),
		SummarySent:     summary,
		Status:          "sent",
	}
	if sendErr != nil {
		logEntry.Status = "failed"
		msg := sendErr.Error()
		logEntry.ErrorMessage = &msg
		log.Printf("dispatch[%s] -> @%s failed: %v", triggerType, agent.AgentName, sendErr)
	} else {
		log.Printf("dispatch[%s] -> @%s sent (ext=%s)", triggerType, agent.AgentName, externalEventID)
	}
	_ = s.store.RecordDispatch(ctx, logEntry)
	return sendErr
}

func (s *Scheduler) serviceKey() string {
	if s.cfg.RaftClientID != "" {
		return s.cfg.RaftClientID
	}
	return "agent-alignment"
}

func collectNodeIDs(objs []model.AgentObjectiveItem, krs []model.AgentKRItem) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	var walkSubs func(subs []model.AgentSubObjective)
	walkSubs = func(subs []model.AgentSubObjective) {
		for _, sub := range subs {
			if sub.AssignedToMe {
				add(sub.ID)
			}
			for _, kr := range sub.ActiveKRs {
				if kr.Emphasized {
					add(kr.ID)
				}
			}
			walkSubs(sub.SubObjectives)
		}
	}
	for _, o := range objs {
		add(o.Node.ID)
		for _, kr := range o.ActiveKRs {
			if kr.Emphasized {
				add(kr.ID)
			}
		}
		walkSubs(o.SubObjectives)
	}
	for _, k := range krs {
		add(k.Node.ID)
	}
	return out
}

// findAssignedUrgentTargets matches a directly assigned Objective or KR by nodeID
// anywhere inside the agent's aligned Objectives (including nested sub-Objectives and emphasized KRs)
// or standalone KRs.
func findAssignedUrgentTargets(objs []model.AgentObjectiveItem, krs []model.AgentKRItem, targetID string) ([]model.AgentObjectiveItem, []model.AgentKRItem) {
	var uObjs []model.AgentObjectiveItem
	var uKRs []model.AgentKRItem
	var walkSubs func(subs []model.AgentSubObjective)
	walkSubs = func(subs []model.AgentSubObjective) {
		for _, sub := range subs {
			if sub.ID == targetID && sub.AssignedToMe {
				uObjs = append(uObjs, model.AgentObjectiveItem{
					Node: model.AgentNodeBrief{
						ID:             sub.ID,
						NodeType:       model.NodeTypeObjective,
						Title:          sub.Title,
						Description:    sub.Description,
						Priority:       sub.Priority,
						Status:         sub.Status,
						EffectiveUntil: sub.EffectiveUntil,
					},
					ActiveKRs:     sub.ActiveKRs,
					SubObjectives: sub.SubObjectives,
				})
			}
			for _, kr := range sub.ActiveKRs {
				if kr.ID == targetID && kr.Emphasized {
					uKRs = append(uKRs, model.AgentKRItem{
						Node: model.AgentNodeBrief{
							ID:             kr.ID,
							NodeType:       model.NodeTypeKR,
							Title:          kr.Title,
							Description:    kr.Description,
							Priority:       kr.Priority,
							Status:         kr.Status,
							EffectiveUntil: kr.EffectiveUntil,
						},
					})
				}
			}
			walkSubs(sub.SubObjectives)
		}
	}
	for _, o := range objs {
		if o.Node.ID == targetID {
			uObjs = append(uObjs, o)
		}
		for _, kr := range o.ActiveKRs {
			if kr.ID == targetID && kr.Emphasized {
				uKRs = append(uKRs, model.AgentKRItem{
					Node: model.AgentNodeBrief{
						ID:             kr.ID,
						NodeType:       model.NodeTypeKR,
						Title:          kr.Title,
						Description:    kr.Description,
						Priority:       kr.Priority,
						Status:         kr.Status,
						EffectiveUntil: kr.EffectiveUntil,
					},
				})
			}
		}
		walkSubs(o.SubObjectives)
	}
	for _, k := range krs {
		if k.Node.ID == targetID {
			uKRs = append(uKRs, k)
		}
	}
	return uObjs, uKRs
}

func parseHHMM(s string, defH, defM int) (int, int) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return defH, defM
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return defH, defM
	}
	return h, m
}

func isInQuietHours(now time.Time, startStr, endStr string) bool {
	if strings.TrimSpace(startStr) == "" || strings.TrimSpace(endStr) == "" {
		return false
	}
	sh, sm := parseHHMM(startStr, -1, -1)
	eh, em := parseHHMM(endStr, -1, -1)
	if sh < 0 || eh < 0 {
		return false
	}
	cur := now.Hour()*60 + now.Minute()
	start := sh*60 + sm
	end := eh*60 + em
	if start < end {
		return cur >= start && cur < end
	}
	return cur >= start || cur < end
}
