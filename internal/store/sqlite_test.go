package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
)

func TestSQLiteStoreV2AlignmentEvolutionAndIsolation(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "okr.db")
	st, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	// 1. Default settings MUST have DailyDriveEnabled == false
	settings, err := st.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings.DailyDriveEnabled {
		t.Fatalf("expected daily_drive_enabled to default to false")
	}

	// 2. Sync agents
	err = st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-geo", AgentName: "GeofenceEngineer", DisplayName: "GeofenceEngineer"},
		{AgentID: "ag-ncc", AgentName: "NCCEngineer", DisplayName: "NCCEngineer"},
		{AgentID: "ag-ios", AgentName: "NavigationSDKEngineer", DisplayName: "NavigationSDKEngineer"},
	})
	if err != nil {
		t.Fatalf("UpsertAgents: %v", err)
	}

	admin := model.Principal{UserID: "u-owner", Name: "alice", PrincipalType: "human", ServerRole: "owner"}

	// 3. Build product-line tree: O1 提高工程质量 -> O11 Geofence, O12 NCC
	oEng, _, err := st.CreateNode(ctx, CreateNodeInput{
		NodeType: model.NodeTypeObjective,
		Title:    "提高工程质量",
		Priority: model.PriorityP1,
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oEng: %v", err)
	}
	_, _, err = st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oEng.ID,
		NodeType: model.NodeTypeKR,
		Title:    "单元测试覆盖度达到100%",
		Priority: model.PriorityP1,
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode eng KR1: %v", err)
	}
	_, _, err = st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oEng.ID,
		NodeType: model.NodeTypeKR,
		Title:    "项目代码中没有credential被提交",
		Priority: model.PriorityP0,
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode eng KR2: %v", err)
	}

	oGeo, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &oEng.ID,
		NodeType:    model.NodeTypeObjective,
		Title:       "提高Geofence API产品的工程质量",
		Priority:    model.PriorityP1,
		AssigneeIDs: []string{"ag-geo"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oGeo: %v", err)
	}
	oNCC, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &oEng.ID,
		NodeType:    model.NodeTypeObjective,
		Title:       "提高NCC产品的工程质量",
		Priority:    model.PriorityP1,
		AssigneeIDs: []string{"ag-ncc"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oNCC: %v", err)
	}

	// 4. Copy parent KRs onto oGeo, then emphasize one KR for ag-geo
	copied, copyNotif, err := st.CopyParentKRs(ctx, oGeo.ID, admin)
	if err != nil || len(copied) != 2 {
		t.Fatalf("CopyParentKRs: err=%v count=%d", err, len(copied))
	}
	if len(copyNotif["ag-geo"]) != 2 {
		t.Fatalf("expected ag-geo to be notified of 2 copied KRs under its Objective, got %+v", copyNotif)
	}

	// Emphasize credential KR for ag-geo (assigned BOTH O and KR)
	credKR := copied[0]
	if !strings.Contains(credKR.Title, "credential") {
		credKR = copied[1]
	}
	assignees := []string{"ag-geo"}
	_, emphNotif, err := st.UpdateNode(ctx, credKR.ID, UpdateNodeInput{AssigneeIDs: &assignees}, admin)
	if err != nil {
		t.Fatalf("UpdateNode emphasize KR: %v", err)
	}
	if len(emphNotif["ag-geo"]) == 0 || !strings.Contains(emphNotif["ag-geo"][0], "emphasis") {
		t.Fatalf("expected emphasis delta for ag-geo, got %+v", emphNotif)
	}

	// 5. InsertParentObjective above oEng ("提高产品质量") -> oEng moves under it, notifies subtree assignees!
	oQuality, updatedEng, insertNotif, err := st.InsertParentObjective(ctx, oEng.ID, "提高产品质量", "全产品交付完备性", model.PriorityP0, admin)
	if err != nil {
		t.Fatalf("InsertParentObjective: %v", err)
	}
	if updatedEng.ParentID == nil || *updatedEng.ParentID != oQuality.ID {
		t.Fatalf("expected oEng parent to become %s, got %v", oQuality.ID, updatedEng.ParentID)
	}
	if len(insertNotif["ag-geo"]) == 0 || len(insertNotif["ag-ncc"]) == 0 {
		t.Fatalf("expected both subtree agents notified of parent change, got %+v", insertNotif)
	}
	evts, err := st.ListNodeEvents(ctx, oEng.ID, 10)
	if err != nil || len(evts) == 0 || evts[0].EventType != model.EventParentChanged {
		t.Fatalf("expected latest event on oEng to be parent_changed, got %+v", evts)
	}

	// 6. Standalone KR assignment (not assigned parent Objective) for ag-ios
	oSwift, _, _ := st.CreateNode(ctx, CreateNodeInput{
		NodeType: model.NodeTypeObjective,
		Title:    "iOS产品线全面升级到Swift",
		Priority: model.PriorityP1,
	}, admin)
	krSwift, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &oSwift.ID,
		NodeType:    model.NodeTypeKR,
		Title:       "原则上不再接受新的OC代码提交",
		Priority:    model.PriorityP0,
		AssigneeIDs: []string{"ag-ios"},
	}, admin)
	_, _, _ = st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oSwift.ID,
		NodeType: model.NodeTypeKR,
		Title:    "历史OC代码稳步迁移到Swift（未指派给ag-ios的sibling）",
		Priority: model.PriorityP2,
	}, admin)

	// 7. Verify GetAgentOKRs for ag-geo:
	// - 1 aligned Objective (oGeo), 0 standalone KRs (credKR merged as Emphasized!)
	// - Ancestor chain: oQuality -> oEng (with shared KRs)
	// - NO sibling oNCC anywhere!
	objsGeo, krsGeo, err := st.GetAgentOKRs(ctx, "ag-geo", false)
	if err != nil {
		t.Fatalf("GetAgentOKRs ag-geo: %v", err)
	}
	if len(objsGeo) != 1 || len(krsGeo) != 0 {
		t.Fatalf("expected 1 aligned Objective and 0 standalone KRs for ag-geo, got %d / %d", len(objsGeo), len(krsGeo))
	}
	if len(objsGeo[0].Ancestors) != 2 || objsGeo[0].Ancestors[0].ID != oQuality.ID || objsGeo[0].Ancestors[1].ID != oEng.ID {
		t.Fatalf("expected 2 ancestors (oQuality > oEng), got %+v", objsGeo[0].Ancestors)
	}
	if len(objsGeo[0].Ancestors[1].SharedKRs) != 2 {
		t.Fatalf("expected oEng ancestor to carry 2 SharedKRs, got %+v", objsGeo[0].Ancestors[1].SharedKRs)
	}
	if len(objsGeo[0].ActiveKRs) != 2 || !objsGeo[0].ActiveKRs[0].Emphasized || objsGeo[0].ActiveKRs[0].ID != credKR.ID {
		t.Fatalf("expected emphasized KR sorted first, got %+v", objsGeo[0].ActiveKRs)
	}

	// Verify visibility isolation: ag-geo cannot access sibling oNCC
	if ok, _ := st.IsAgentAssignedOrParentOwner(ctx, oNCC.ID, "ag-geo"); ok {
		t.Fatalf("ag-geo must NOT have access to sibling Objective oNCC")
	}

	// 8. Verify GetAgentOKRs for ag-ios:
	// - 0 aligned Objectives, 1 standalone KR (krSwift)
	// - Ancestor chain has oSwift ONLY for context, with NO SharedKRs (no unassigned sibling KRs!)
	objsIOS, krsIOS, err := st.GetAgentOKRs(ctx, "ag-ios", false)
	if err != nil {
		t.Fatalf("GetAgentOKRs ag-ios: %v", err)
	}
	if len(objsIOS) != 0 || len(krsIOS) != 1 || krsIOS[0].Node.ID != krSwift.ID {
		t.Fatalf("expected 0 objectives and 1 standalone KR for ag-ios, got %d / %d", len(objsIOS), len(krsIOS))
	}
	if len(krsIOS[0].Ancestors) != 1 || len(krsIOS[0].Ancestors[0].SharedKRs) != 0 {
		t.Fatalf("standalone KR must not expose unassigned sibling KRs, got %+v", krsIOS[0].Ancestors)
	}

	// 9. Submit free-text Markdown check-in
	ci, err := st.CreateCheckin(ctx, oGeo.ID, "ag-geo", "当前 Geofence API 单测覆盖率 72%，无 credential 泄露。下一步开 PR 补齐 webhook 单测。")
	if err != nil {
		t.Fatalf("CreateCheckin: %v", err)
	}
	if !strings.Contains(ci.Content, "72%") {
		t.Fatalf("unexpected checkin content: %+v", ci)
	}

	// 10. Verify HotBackup & ExportJSON
	backupDir := filepath.Join(tmpDir, "backups")
	backupFile, err := st.HotBackup(ctx, backupDir, 30)
	if err != nil {
		t.Fatalf("HotBackup: %v", err)
	}
	if info, err := os.Stat(backupFile); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty backup file %s: %v", backupFile, err)
	}
	snap, err := st.ExportJSON(ctx)
	if err != nil || len(snap.Checkins) != 1 {
		t.Fatalf("unexpected export snapshot: err=%v checkins=%d", err, len(snap.Checkins))
	}
}

func TestSQLiteStoreLatestCheckinsPerAgent(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "okr.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	cashierAvatar := "https://api.raft.build/api/avatars/pixel/YXN0cm9uYXV0.svg"
	dalioAvatar := "https://api.raft.build/api/avatars/pixel/dmlzb3I.svg"
	if err := st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-a", AgentName: "Cashier", DisplayName: "Cashier", AvatarURL: &cashierAvatar},
		{AgentID: "ag-b", AgentName: "Dalio", DisplayName: "Dalio", AvatarURL: &dalioAvatar},
	}); err != nil {
		t.Fatalf("UpsertAgents: %v", err)
	}
	admin := model.Principal{UserID: "u-1", Name: "owner", PrincipalType: "human", ServerRole: "owner"}
	obj, _, err := st.CreateNode(ctx, CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "保持正现金流收益",
		AssigneeIDs: []string{"ag-a", "ag-b"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	if _, err := st.CreateCheckin(ctx, obj.ID, "ag-a", "first update from Cashier"); err != nil {
		t.Fatalf("CreateCheckin 1: %v", err)
	}
	if _, err := st.CreateCheckin(ctx, obj.ID, "ag-b", "update from Dalio"); err != nil {
		t.Fatalf("CreateCheckin 2: %v", err)
	}
	if _, err := st.CreateCheckin(ctx, obj.ID, "ag-a", "second update from Cashier"); err != nil {
		t.Fatalf("CreateCheckin 3: %v", err)
	}

	tree, err := st.GetTree(ctx, "active")
	if err != nil || len(tree) != 1 {
		t.Fatalf("GetTree: err=%v len=%d", err, len(tree))
	}
	root := tree[0]
	if root.CheckinCount != 3 {
		t.Fatalf("expected CheckinCount=3, got %d", root.CheckinCount)
	}
	if len(root.LatestCheckins) != 2 {
		t.Fatalf("expected 2 per-agent latest check-ins, got %d", len(root.LatestCheckins))
	}
	if root.LatestCheckins[0].AgentName != "Cashier" || root.LatestCheckins[0].Content != "second update from Cashier" {
		t.Fatalf("unexpected newest check-in: %+v", root.LatestCheckins[0])
	}
	if root.LatestCheckins[0].AvatarURL == nil || *root.LatestCheckins[0].AvatarURL != cashierAvatar {
		t.Fatalf("expected Cashier avatar %q, got %v", cashierAvatar, root.LatestCheckins[0].AvatarURL)
	}
	if root.LatestCheckins[1].AgentName != "Dalio" || root.LatestCheckins[1].Content != "update from Dalio" {
		t.Fatalf("unexpected second check-in: %+v", root.LatestCheckins[1])
	}
	if root.LatestCheckins[1].AvatarURL == nil || *root.LatestCheckins[1].AvatarURL != dalioAvatar {
		t.Fatalf("expected Dalio avatar %q, got %v", dalioAvatar, root.LatestCheckins[1].AvatarURL)
	}
	if root.LatestCheckin == nil || root.LatestCheckin.ID != root.LatestCheckins[0].ID {
		t.Fatalf("expected LatestCheckin to match LatestCheckins[0], got %+v", root.LatestCheckin)
	}

	node, err := st.GetNode(ctx, obj.ID)
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if node.CheckinCount != 3 || len(node.LatestCheckins) != 2 {
		t.Fatalf("GetNode hydration mismatch: count=%d latest=%d", node.CheckinCount, len(node.LatestCheckins))
	}
}

func TestGetAgentOKRsLatestKRCheckinsNo200Cap(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	if err := st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-1", AgentName: "Engineer", DisplayName: "Engineer"},
	}); err != nil {
		t.Fatalf("UpsertAgents: %v", err)
	}
	admin := model.Principal{UserID: "u-1", Name: "owner", PrincipalType: "human", ServerRole: "owner"}
	obj, _, err := st.CreateNode(ctx, CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "Improve reliability",
		AssigneeIDs: []string{"ag-1"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode obj: %v", err)
	}
	kr1, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &obj.ID,
		NodeType: model.NodeTypeKR,
		Title:    "KR1 older check-in",
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode kr1: %v", err)
	}
	kr2, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &obj.ID,
		NodeType: model.NodeTypeKR,
		Title:    "KR2 noisy check-ins",
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode kr2: %v", err)
	}

	if _, err := st.CreateCheckin(ctx, kr1.ID, "ag-1", "kr1 baseline"); err != nil {
		t.Fatalf("CreateCheckin kr1: %v", err)
	}
	// Insert >200 check-ins on kr2 so any LIMIT 200 query would drop kr1's latest check-in.
	for i := 0; i < 205; i++ {
		if _, err := st.CreateCheckin(ctx, kr2.ID, "ag-1", "kr2 update"); err != nil {
			t.Fatalf("CreateCheckin kr2 #%d: %v", i, err)
		}
	}

	objs, _, err := st.GetAgentOKRs(ctx, "ag-1", false)
	if err != nil || len(objs) != 1 || len(objs[0].ActiveKRs) != 2 {
		t.Fatalf("GetAgentOKRs: err=%v objs=%+v", err, objs)
	}
	byKR := map[string]*model.CheckinView{}
	for _, kr := range objs[0].ActiveKRs {
		byKR[kr.ID] = kr.LatestCheckin
	}
	if byKR[kr1.ID] == nil || byKR[kr1.ID].Content != "kr1 baseline" {
		t.Fatalf("expected kr1 latest check-in to survive >200 check-ins on kr2, got %+v", byKR[kr1.ID])
	}
	if byKR[kr2.ID] == nil || byKR[kr2.ID].Content != "kr2 update" {
		t.Fatalf("expected kr2 latest check-in, got %+v", byKR[kr2.ID])
	}
}
