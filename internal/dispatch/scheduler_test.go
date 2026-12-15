package dispatch

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
)

type sentEvent struct {
	AgentName string
	Summary   string
	ExtID     string
}

type mockSender struct {
	mu          sync.Mutex
	events      []sentEvent
	agents      []model.AgentCache
	listCalls   int
}

func (m *mockSender) SendAgentEvent(ctx context.Context, serverSlug, serverID, agentName, kind, summary, externalEventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, sentEvent{AgentName: agentName, Summary: summary, ExtID: externalEventID})
	return nil
}

func (m *mockSender) ListInstallationAgents(ctx context.Context, serverID string) ([]model.AgentCache, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.listCalls++
	return m.agents, nil
}

func TestSchedulerV2DefaultOffAndEnglishPrompts(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	_ = st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-1", AgentName: "PilotAgent", DisplayName: "PilotAgent"},
		{AgentID: "ag-2", AgentName: "QuietAgent", DisplayName: "QuietAgent"},
	})
	admin := model.Principal{UserID: "u-1", Name: "owner", PrincipalType: "human", ServerRole: "owner"}
	_, _, _ = st.CreateNode(ctx, store.CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "提高Geofence工程质量",
		Priority:    model.PriorityP1,
		AssigneeIDs: []string{"ag-1", "ag-2"},
	}, admin)

	sender := &mockSender{}
	sched := NewScheduler(config.Config{RaftClientID: "agent-alignment"}, st, sender)
	sched.nowFunc = func() time.Time { return time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC) }

	// 1. Default OFF: Tick must send ZERO periodic drives
	sched.Tick(ctx)
	if len(sender.events) != 0 {
		t.Fatalf("expected 0 events when daily_drive_enabled=false, got %d", len(sender.events))
	}

	// 2. Opt in ag-1 as pilot -> only ag-1 gets periodic check-in, idempotent
	if err := st.SetAgentDailyDrive(ctx, "ag-1", true); err != nil {
		t.Fatalf("SetAgentDailyDrive: %v", err)
	}
	sched.Tick(ctx)
	sched.Tick(ctx)
	if len(sender.events) != 1 || sender.events[0].AgentName != "PilotAgent" {
		t.Fatalf("expected 1 periodic check-in for PilotAgent, got %+v", sender.events)
	}
	periodic := sender.events[0].Summary
	if strings.Contains(periodic, "\n") || len([]rune(periodic)) > MaxEventRunes {
		t.Fatalf("invalid event summary format: %q", periodic)
	}
	if !strings.HasPrefix(periodic, "[OKR Check-in ") || strings.Contains(periodic, "MEMORY.md") {
		t.Fatalf("periodic prompt must be English v3 without MEMORY.md assumption, got %q", periodic)
	}

	// 3. Debounced okr_changed coalesces multiple deltas into 1 English event without internal file assumptions
	sched.QueueNotifications(ctx, map[string][]string{
		"ag-1": {"Parent changed: top-level -> Improve quality", "Added emphasis on KR credential check"},
	}, "obj_1")
	ps := sched.PendingStatus()
	if ps.PendingAgents != 1 || ps.PendingChanges != 2 {
		t.Fatalf("unexpected pending status: %+v", ps)
	}
	flushed := sched.FlushNow(ctx)
	if flushed != 1 || len(sender.events) != 2 {
		t.Fatalf("expected 1 flushed change event, got flushed=%d total=%d", flushed, len(sender.events))
	}
	assigned := sender.events[1].Summary
	if !strings.HasPrefix(assigned, "[OKR Assigned]") || !strings.Contains(assigned, "Immediately inspect") || !strings.Contains(assigned, "submit-checkin") {
		t.Fatalf("unexpected okr_assigned prompt: %q", assigned)
	}
	if strings.Contains(assigned, "MEMORY.md") || strings.Contains(assigned, "okr-notes.md") {
		t.Fatalf("okr_assigned prompt must not prescribe internal filenames: %q", assigned)
	}

	// Non-assignment update should instruct check-in ONLY for material changes
	minorEdit := FormatChangeSummary([]string{`KR (kr_1): Renamed "Learn form the errors" -> "Learn from the errors" (by @alice)`}, true, "agent-alignment")
	if !strings.HasPrefix(minorEdit, "[OKR Updated]") || !strings.Contains(minorEdit, "ONLY if this change materially affects") {
		t.Fatalf("expected conditional check-in wording for non-assignment update, got: %q", minorEdit)
	}
}

func TestRenderMyOKRsTextV3Format(t *testing.T) {
	resp := model.MyOKRsResponse{
		AgentID:   "ag-svc",
		AgentName: "ServiceEngineer",
		AlignedObjectives: []model.AgentObjectiveItem{
			{
				Node:           model.AgentNodeBrief{ID: "obj_121", Title: "Improve service engineering quality", Priority: model.PriorityP1},
				AssignedByName: "alice",
				Ancestors: []model.AncestorRef{
					{
						ID: "obj_1", Title: "Improve product quality",
						SharedKRs: []model.SharedKRRef{{ID: "kr_shared", Title: "Follow safe rollout checklist"}},
					},
				},
				ActiveKRs: []model.AgentKRBrief{
					{
						ID: "kr_1", Title: "Zero credential leaks", Priority: model.PriorityP0, Emphasized: true,
						LatestCheckin: &model.CheckinView{
							ID: "chk_1", NodeID: "kr_1", Content: "CI secret scanner enabled", CreatedAt: "2026-12-14T08:00:00Z",
						},
					},
					{ID: "kr_2", Title: "Unit test coverage >= 80%", Priority: model.PriorityP1},
				},
				RecentEvents: []model.NodeEvent{
					{ID: "evt_1", Summary: "Assigned to @ServiceEngineer", ActorName: "alice", CreatedAt: "2026-12-08T22:21:28Z"},
				},
			},
			{
				Node: model.AgentNodeBrief{ID: "obj_empty", Title: "Explore next-gen evals", Priority: model.PriorityP2},
			},
		},
	}
	txt := RenderMyOKRsText(resp)
	if !strings.Contains(txt, "★ FOCUS") || !strings.Contains(txt, "Shared KR: Follow safe rollout checklist") {
		t.Fatalf("missing expected v3 sections in RenderMyOKRsText:\n%s", txt)
	}
	if !strings.Contains(txt, "    Your last check-in: [2026-12-14] CI secret scanner enabled") {
		t.Fatalf("missing KR latest check-in in RenderMyOKRsText:\n%s", txt)
	}
	if !strings.Contains(txt, "    Your last check-in: None yet.") {
		t.Fatalf("missing KR without check-in marker in RenderMyOKRsText:\n%s", txt)
	}
	// Objective with active KRs and no Objective check-in should not show a misleading top-level "None yet.",
	// while an Objective without active KRs should still show "- Your last check-in: None yet.".
	parts := strings.Split(txt, "### Explore next-gen evals")
	if len(parts) != 2 {
		t.Fatalf("expected second Objective section:\n%s", txt)
	}
	if strings.Contains(parts[0], "\n- Your last check-in: None yet.") {
		t.Fatalf("Objective with active KRs should not display top-level None yet.:\n%s", parts[0])
	}
	if !strings.Contains(parts[1], "\n- Your last check-in: None yet.") {
		t.Fatalf("Objective without active KRs should display top-level None yet.:\n%s", parts[1])
	}
	if !strings.Contains(txt, "report progress related to shared ancestor KRs under your own Objective or KR") {
		t.Fatalf("missing shared ancestor KR guidance in RenderMyOKRsText:\n%s", txt)
	}
	if !strings.Contains(txt, "- Assigned by: @alice") || !strings.Contains(txt, "Assigned to @ServiceEngineer (by @alice)") {
		t.Fatalf("missing assigner/actor attribution in RenderMyOKRsText:\n%s", txt)
	}
	if strings.Contains(txt, "MEMORY.md") || strings.Contains(txt, "memory_snippet") {
		t.Fatalf("RenderMyOKRsText must not mention MEMORY.md or memory_snippet:\n%s", txt)
	}
	if strings.Contains(txt, "[P0]") || strings.Contains(txt, "[P1]") || strings.Contains(txt, "[P2]") {
		t.Fatalf("RenderMyOKRsText must not render priority tags:\n%s", txt)
	}
}

func TestRenderMyOKRsTextSubtreeAndBoundedLongNotifications(t *testing.T) {
	deadline := "2026-12-31"
	resp := model.MyOKRsResponse{
		AgentID:   "ag-lead",
		AgentName: "LeadAgent",
		AlignedObjectives: []model.AgentObjectiveItem{
			{
				Node: model.AgentNodeBrief{ID: "obj_top", Title: "Platform Reliability", Priority: model.PriorityP0},
				SubObjectives: []model.AgentSubObjective{
					{
						ID:        "obj_sub",
						Title:     "Geofence Quality",
						Assignees: []string{"GeofenceEngineer"},
						ActiveKRs: []model.AgentKRBrief{
							{ID: "kr_sub1", Title: "Coverage >= 80%", Assignees: []string{"GeofenceEngineer"}},
						},
						SubObjectives: []model.AgentSubObjective{
							{
								ID:             "obj_leaf",
								Title:          "Polygon Engine",
								AssignedToMe:   true,
								AssignedByName: "alice",
								Assignees:      []string{"LeadAgent"},
								RecentEvents: []model.NodeEvent{
									{ID: "evt_sub", Summary: "Assigned to @LeadAgent", ActorName: "alice", CreatedAt: "2026-12-14T10:00:00Z"},
								},
								ActiveKRs: []model.AgentKRBrief{
									{
										ID: "kr_leaf1", Title: "Fuzz 1M polygons/day", Emphasized: true,
										AssignedByName: "alice", EffectiveUntil: &deadline,
										RecentEvents: []model.NodeEvent{
											{ID: "evt_kr", Summary: "KR emphasized for @LeadAgent", ActorName: "alice", CreatedAt: "2026-12-14T10:05:00Z"},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
	txt := RenderMyOKRsText(resp)
	for _, want := range []string{
		"Subtree (Sub-Objectives & their KRs under this Objective):",
		"Objective: Geofence Quality (`obj_sub`) [owners: @GeofenceEngineer]",
		"KR: Coverage >= 80% (`kr_sub1`) [owners: @GeofenceEngineer]",
		"★ ASSIGNED Objective: Polygon Engine (`obj_leaf`) [owners: @LeadAgent]",
		"Assigned by: @alice",
		"Effective until: 2026-12-31",
		"KR emphasized for @LeadAgent (by @alice)",
		"Assigned to @LeadAgent (by @alice)",
		"★ FOCUS KR: Fuzz 1M polygons/day (`kr_leaf1`)",
	} {
		if !strings.Contains(txt, want) {
			t.Fatalf("expected %q in RenderMyOKRsText:\n%s", want, txt)
		}
	}

	// Long batched notifications must preserve KR routing guidance within MaxEventRunes
	var manyChanges []string
	for i := 0; i < 20; i++ {
		manyChanges = append(manyChanges, `Under "Platform Reliability" (obj_top), KR added: "Very long Key Result title describing a detailed operational reliability standard across all services and regions" (kr_1234567890) (by @owner)`)
	}
	summary := FormatChangeSummary(manyChanges, true, "nextbillion-okr")
	if len([]rune(summary)) > MaxEventRunes {
		t.Fatalf("summary exceeded MaxEventRunes: %d", len([]rune(summary)))
	}
	if !strings.Contains(summary, checkinNodeGuidance) {
		t.Fatalf("long change notification lost checkinNodeGuidance:\n%s", summary)
	}
	if !strings.Contains(summary, "get-my-okrs") {
		t.Fatalf("long change notification lost get-my-okrs instruction:\n%s", summary)
	}

	var manyObjs []model.AgentObjectiveItem
	for i := 0; i < 30; i++ {
		manyObjs = append(manyObjs, model.AgentObjectiveItem{
			Node: model.AgentNodeBrief{ID: "obj_long_123456", Title: "Long Objective Title Spanning Multiple Engineering Initiatives"},
		})
	}
	periodic := FormatPeriodicCheckinSummary("2026-12-15", manyObjs, nil, "nextbillion-okr")
	if len([]rune(periodic)) > MaxEventRunes {
		t.Fatalf("periodic summary exceeded MaxEventRunes: %d", len([]rune(periodic)))
	}
	if !strings.Contains(periodic, checkinNodeGuidance) {
		t.Fatalf("long periodic notification lost checkinNodeGuidance:\n%s", periodic)
	}
}

func TestSchedulerAutoSyncsAgents(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	sender := &mockSender{
		agents: []model.AgentCache{
			{AgentID: "ag-1", AgentName: "Alpha", DisplayName: "Alpha"},
			{AgentID: "ag-2", AgentName: "Beta", DisplayName: "Beta"},
		},
	}
	_ = st.SaveServerMeta(ctx, "srv-1", "test-server", "Test Server")
	now := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	sched := NewScheduler(config.Config{}, st, sender)
	sched.nowFunc = func() time.Time { return now }

	// First tick syncs immediately
	sched.Tick(ctx)
	if sender.listCalls != 1 {
		t.Fatalf("expected 1 ListInstallationAgents call, got %d", sender.listCalls)
	}
	agents, err := st.ListAgentSummaries(ctx, 48)
	if err != nil || len(agents) != 2 {
		t.Fatalf("expected 2 synced agents in store, got len=%d err=%v", len(agents), err)
	}

	// Subsequent tick within 15m does not re-sync
	now = now.Add(5 * time.Minute)
	sched.Tick(ctx)
	if sender.listCalls != 1 {
		t.Fatalf("expected throttled sync (still 1 call), got %d", sender.listCalls)
	}

	// After 15m, next tick syncs again
	now = now.Add(11 * time.Minute)
	sched.Tick(ctx)
	if sender.listCalls != 2 {
		t.Fatalf("expected 2nd sync after 15m, got %d", sender.listCalls)
	}
}

func TestSchedulerPersistsPendingAcrossRestart(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	_ = st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-1", AgentName: "AgentHarnessEngineer", DisplayName: "AgentHarnessEngineer", IsActive: true},
	})
	admin := model.Principal{UserID: "u1", Name: "owner", PrincipalType: "human", ServerRole: "owner"}
	obj, notifs, err := st.CreateNode(ctx, store.CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "Find the best practice",
		AssigneeIDs: []string{"ag-1"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if len(notifs["ag-1"]) == 0 || !strings.Contains(notifs["ag-1"][0], "(by @owner)") {
		t.Fatalf("expected actor attribution in CreateNode delta, got %+v", notifs["ag-1"])
	}
	objs, _, err := st.GetAgentOKRs(ctx, "ag-1", false)
	if err != nil || len(objs) != 1 || objs[0].AssignedByName != "owner" {
		t.Fatalf("expected AssignedByName=owner in GetAgentOKRs, got objs=%+v err=%v", objs, err)
	}

	now := time.Date(2026, 12, 8, 22, 21, 28, 0, time.UTC)
	sender1 := &mockSender{}
	sched1 := NewScheduler(config.Config{RaftClientID: "agent-alignment"}, st, sender1)
	sched1.nowFunc = func() time.Time { return now }

	sched1.QueueNotifications(ctx, map[string][]string{
		"ag-1": {`You were aligned to Objective "Find the best practice"`},
	}, obj.ID)

	if pending := sched1.PendingForNode(ctx, obj.ID); len(pending) != 1 || pending[0].AgentName != "AgentHarnessEngineer" {
		t.Fatalf("expected 1 pending notification for node, got %+v", pending)
	}

	// Simulate process restart 13 seconds later before the 60s debounce fires
	sender2 := &mockSender{}
	sched2 := NewScheduler(config.Config{RaftClientID: "agent-alignment"}, st, sender2)
	sched2.nowFunc = func() time.Time { return now.Add(13 * time.Second) }

	if ps := sched2.PendingStatus(); ps.PendingAgents != 1 || ps.PendingChanges != 1 {
		t.Fatalf("expected restored pending notification after restart, got %+v", ps)
	}

	// Advance past 60s debounce window and tick
	sched2.nowFunc = func() time.Time { return now.Add(65 * time.Second) }
	sched2.Tick(ctx)

	if len(sender2.events) != 1 {
		t.Fatalf("expected 1 delivered event after restart + debounce, got %d", len(sender2.events))
	}
	if ps := sched2.PendingStatus(); ps.PendingAgents != 0 {
		t.Fatalf("expected 0 pending after flush, got %+v", ps)
	}

	// Verify node dispatch logs include the delivered event
	logs, err := st.ListNodeDispatchLogs(ctx, obj.ID, 10)
	if err != nil || len(logs) != 1 || logs[0].Status != "sent" {
		t.Fatalf("expected 1 sent node dispatch log, got len=%d err=%v logs=%+v", len(logs), err, logs)
	}

	// Verify pending table is empty after flush
	remaining, err := st.ListPendingNotifications(ctx)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 persisted pending rows after flush, got len=%d err=%v", len(remaining), err)
	}
}

func TestScheduledRemindersForNestedAssignedObjectivesAndKRs(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	_ = st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-lead", AgentName: "LeadAgent", DisplayName: "LeadAgent", IsActive: true},
	})
	if err := st.SetAgentDailyDrive(ctx, "ag-lead", true); err != nil {
		t.Fatalf("SetAgentDailyDrive: %v", err)
	}
	admin := model.Principal{UserID: "u1", Name: "owner", PrincipalType: "human", ServerRole: "owner"}

	oTop, _, err := st.CreateNode(ctx, store.CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "Top Objective",
		Priority:    model.PriorityP1,
		AssigneeIDs: []string{"ag-lead"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oTop: %v", err)
	}
	urgentHours := 4
	oChild, _, err := st.CreateNode(ctx, store.CreateNodeInput{
		ParentID:           &oTop.ID,
		NodeType:           model.NodeTypeObjective,
		Title:              "Urgent Nested Objective",
		Priority:           model.PriorityP0,
		DriveIntervalHours: &urgentHours,
		AssigneeIDs:        []string{"ag-lead"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oChild: %v", err)
	}
	krChild, _, err := st.CreateNode(ctx, store.CreateNodeInput{
		ParentID:           &oChild.ID,
		NodeType:           model.NodeTypeKR,
		Title:              "Urgent Nested KR",
		Priority:           model.PriorityP0,
		DriveIntervalHours: &urgentHours,
		AssigneeIDs:        []string{"ag-lead"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode krChild: %v", err)
	}

	sender := &mockSender{}
	sched := NewScheduler(config.Config{RaftClientID: "agent-alignment"}, st, sender)
	// 10:00 Asia/Shanghai (02:00 UTC) triggers both daily drive and urgent drives
	sched.nowFunc = func() time.Time { return time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC) }

	sched.Tick(ctx)

	// Expect 1 daily_drive + 2 urgent_drive events (oChild + krChild)
	if len(sender.events) != 3 {
		t.Fatalf("expected 3 events (1 daily + 2 nested urgent), got %d: %+v", len(sender.events), sender.events)
	}
	// Verify per-node dispatch logs include daily_drive AND urgent_drive for nested oChild and krChild
	childLogs, err := st.ListNodeDispatchLogs(ctx, oChild.ID, 10)
	if err != nil || len(childLogs) < 2 {
		t.Fatalf("expected daily + urgent dispatch logs on nested oChild, got err=%v logs=%+v", err, childLogs)
	}
	krLogs, err := st.ListNodeDispatchLogs(ctx, krChild.ID, 10)
	if err != nil || len(krLogs) < 2 {
		t.Fatalf("expected daily + urgent dispatch logs on nested krChild, got err=%v logs=%+v", err, krLogs)
	}
}
