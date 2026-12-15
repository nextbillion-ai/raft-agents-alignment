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
	if ok, _ := st.IsAgentAssignedOrAncestorOwner(ctx, oNCC.ID, "ag-geo"); ok {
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

func TestObjectiveSubtreeVisibilityAndBubbleUpNotifications(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	if err := st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-lead", AgentName: "LeadAgent", DisplayName: "Lead"},
		{AgentID: "ag-sub", AgentName: "SubAgent", DisplayName: "Sub"},
		{AgentID: "ag-leaf", AgentName: "LeafAgent", DisplayName: "Leaf"},
		{AgentID: "ag-other", AgentName: "OtherAgent", DisplayName: "Other"},
	}); err != nil {
		t.Fatalf("UpsertAgents: %v", err)
	}
	admin := model.Principal{UserID: "u-1", Name: "owner", PrincipalType: "human", ServerRole: "owner"}

	// Root Objective owned by ag-lead + unrelated sibling branch owned by ag-other
	oTop, _, err := st.CreateNode(ctx, CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "Platform Reliability",
		AssigneeIDs: []string{"ag-lead"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oTop: %v", err)
	}
	oOther, _, err := st.CreateNode(ctx, CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "Unrelated Initiative",
		AssigneeIDs: []string{"ag-other"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oOther: %v", err)
	}

	// 1. Creating a Sub-Objective under oTop must notify ag-lead
	oSub, notifs, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &oTop.ID,
		NodeType:    model.NodeTypeObjective,
		Title:       "Geofence Quality",
		AssigneeIDs: []string{"ag-sub"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oSub: %v", err)
	}
	if len(notifs["ag-lead"]) == 0 || !strings.Contains(notifs["ag-lead"][0], "sub-Objective added") {
		t.Fatalf("expected ag-lead notification for new sub-Objective, got %+v", notifs["ag-lead"])
	}
	if len(notifs["ag-other"]) != 0 {
		t.Fatalf("unrelated agent should not be notified, got %+v", notifs["ag-other"])
	}

	// 2. Creating a 3rd-level Sub-Objective and nested KR must notify BOTH ag-sub and ag-lead
	oLeaf, notifs, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &oSub.ID,
		NodeType:    model.NodeTypeObjective,
		Title:       "Polygon Engine",
		AssigneeIDs: []string{"ag-leaf"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oLeaf: %v", err)
	}
	if len(notifs["ag-sub"]) == 0 || len(notifs["ag-lead"]) == 0 {
		t.Fatalf("expected both ag-sub and ag-lead notified for oLeaf, got sub=%+v lead=%+v", notifs["ag-sub"], notifs["ag-lead"])
	}

	krLeaf, notifs, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oLeaf.ID,
		NodeType: model.NodeTypeKR,
		Title:    "Fuzz 1M polygons/day",
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode krLeaf: %v", err)
	}
	if len(notifs["ag-leaf"]) == 0 || len(notifs["ag-sub"]) == 0 || len(notifs["ag-lead"]) == 0 {
		t.Fatalf("expected leaf/sub/lead all notified for new nested KR, got %+v", notifs)
	}

	krSub, notifs, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oSub.ID,
		NodeType: model.NodeTypeKR,
		Title:    "Unit test coverage >= 80%",
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode krSub: %v", err)
	}
	if len(notifs["ag-lead"]) == 0 || !strings.Contains(notifs["ag-lead"][0], "KR added") {
		t.Fatalf("expected ag-lead notified for krSub, got %+v", notifs["ag-lead"])
	}

	// 3. GetAgentOKRs for ag-lead must return the full subtree under oTop (and NOT oOther)
	objs, standalone, err := st.GetAgentOKRs(ctx, "ag-lead", false)
	if err != nil || len(objs) != 1 || len(standalone) != 0 {
		t.Fatalf("GetAgentOKRs ag-lead: err=%v objs=%d standalone=%d", err, len(objs), len(standalone))
	}
	if len(objs[0].SubObjectives) != 1 || objs[0].SubObjectives[0].ID != oSub.ID {
		t.Fatalf("expected oSub in oTop.SubObjectives, got %+v", objs[0].SubObjectives)
	}
	subView := objs[0].SubObjectives[0]
	if len(subView.ActiveKRs) != 1 || subView.ActiveKRs[0].ID != krSub.ID {
		t.Fatalf("expected krSub in oSub.ActiveKRs, got %+v", subView.ActiveKRs)
	}
	if len(subView.SubObjectives) != 1 || subView.SubObjectives[0].ID != oLeaf.ID {
		t.Fatalf("expected oLeaf in oSub.SubObjectives, got %+v", subView.SubObjectives)
	}
	leafView := subView.SubObjectives[0]
	if len(leafView.ActiveKRs) != 1 || leafView.ActiveKRs[0].ID != krLeaf.ID {
		t.Fatalf("expected krLeaf in oLeaf.ActiveKRs, got %+v", leafView.ActiveKRs)
	}
	if len(subView.Assignees) != 1 || subView.Assignees[0] != "SubAgent" {
		t.Fatalf("expected SubAgent in oSub.Assignees, got %+v", subView.Assignees)
	}

	// 4. Ancestor owner permissions vs isolation
	if ok, _ := st.IsAgentAssignedOrAncestorOwner(ctx, krLeaf.ID, "ag-lead"); !ok {
		t.Fatalf("ag-lead should have subtree access to krLeaf")
	}
	if ok, _ := st.IsAgentAssignedOrAncestorOwner(ctx, oLeaf.ID, "ag-lead"); !ok {
		t.Fatalf("ag-lead should have subtree access to oLeaf")
	}
	if ok, _ := st.IsAgentAssignedOrAncestorOwner(ctx, oOther.ID, "ag-lead"); ok {
		t.Fatalf("ag-lead must NOT have access to unrelated oOther")
	}
	if ok, _ := st.IsAgentAssignedOrAncestorOwner(ctx, oTop.ID, "ag-sub"); ok {
		t.Fatalf("ag-sub must NOT have access to parent oTop")
	}

	// 5. Completing krLeaf notifies ag-lead and hides krLeaf when includeArchived=false
	completed := model.StatusCompleted
	_, notifs, err = st.UpdateNode(ctx, krLeaf.ID, UpdateNodeInput{Status: &completed}, admin)
	if err != nil {
		t.Fatalf("UpdateNode complete krLeaf: %v", err)
	}
	if len(notifs["ag-lead"]) == 0 || !strings.Contains(notifs["ag-lead"][0], "status changed to completed") {
		t.Fatalf("expected ag-lead notified when krLeaf completed, got %+v", notifs["ag-lead"])
	}
	objs, _, _ = st.GetAgentOKRs(ctx, "ag-lead", false)
	if len(objs[0].SubObjectives[0].SubObjectives[0].ActiveKRs) != 0 {
		t.Fatalf("completed krLeaf should be hidden when includeArchived=false")
	}
	objsWithArchived, _, _ := st.GetAgentOKRs(ctx, "ag-lead", true)
	if len(objsWithArchived[0].SubObjectives[0].SubObjectives[0].ActiveKRs) != 1 {
		t.Fatalf("completed krLeaf should be visible when includeArchived=true")
	}

	// 6. Archiving oLeaf notifies ag-lead and ag-sub
	archived := model.StatusArchived
	_, notifs, err = st.UpdateNode(ctx, oLeaf.ID, UpdateNodeInput{Status: &archived}, admin)
	if err != nil {
		t.Fatalf("UpdateNode archive oLeaf: %v", err)
	}
	if len(notifs["ag-lead"]) == 0 || !strings.Contains(notifs["ag-lead"][0], "status changed to archived") {
		t.Fatalf("expected ag-lead notified when oLeaf archived, got %+v", notifs["ag-lead"])
	}
	if len(notifs["ag-sub"]) == 0 || !strings.Contains(notifs["ag-sub"][0], "status changed to archived") {
		t.Fatalf("expected ag-sub notified when oLeaf archived, got %+v", notifs["ag-sub"])
	}

	// 7. Assigning ag-lead directly to oSub and krSub deduplicates them inside oTop's subtree
	bothLeadSub := []string{"ag-sub", "ag-lead"}
	_, notifs, err = st.UpdateNode(ctx, oSub.ID, UpdateNodeInput{AssigneeIDs: &bothLeadSub}, admin)
	if err != nil {
		t.Fatalf("UpdateNode assign ag-lead to oSub: %v", err)
	}
	if len(notifs["ag-lead"]) == 0 || !strings.Contains(notifs["ag-lead"][0], "Newly assigned") {
		t.Fatalf("expected direct assignment delta for ag-lead, got %+v", notifs["ag-lead"])
	}
	onlyLead := []string{"ag-lead"}
	_, _, err = st.UpdateNode(ctx, krSub.ID, UpdateNodeInput{AssigneeIDs: &onlyLead}, admin)
	if err != nil {
		t.Fatalf("UpdateNode assign ag-lead to krSub: %v", err)
	}
	objs, standalone, err = st.GetAgentOKRs(ctx, "ag-lead", false)
	if err != nil || len(objs) != 1 || len(standalone) != 0 {
		t.Fatalf("expected oSub & krSub deduplicated under oTop, got objs=%d standalone=%d", len(objs), len(standalone))
	}
	if !objs[0].SubObjectives[0].AssignedToMe || !objs[0].SubObjectives[0].ActiveKRs[0].Emphasized {
		t.Fatalf("expected AssignedToMe=true on oSub and Emphasized=true on krSub: %+v", objs[0].SubObjectives[0])
	}

	// 8. Deleting a leaf sub-Objective notifies ancestor Objective owner ag-lead
	oTemp, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oSub.ID,
		NodeType: model.NodeTypeObjective,
		Title:    "Temporary Sub-O",
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oTemp: %v", err)
	}
	notifs, err = st.DeleteNode(ctx, oTemp.ID, admin)
	if err != nil {
		t.Fatalf("DeleteNode oTemp: %v", err)
	}
	if len(notifs["ag-lead"]) == 0 || !strings.Contains(notifs["ag-lead"][0], "removed Objective") {
		t.Fatalf("expected ag-lead notified when leaf sub-Objective deleted, got %+v", notifs["ag-lead"])
	}
}

func TestSubtreeEdgeCasesInactiveIntermediateDeepNestingMetadataAndScopedMoves(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	if err := st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-root", AgentName: "RootOwner", DisplayName: "RootOwner"},
		{AgentID: "ag-a", AgentName: "BranchAOwner", DisplayName: "BranchAOwner"},
		{AgentID: "ag-b", AgentName: "BranchBOwner", DisplayName: "BranchBOwner"},
		{AgentID: "ag-m", AgentName: "MovableOwner", DisplayName: "MovableOwner"},
	}); err != nil {
		t.Fatalf("UpsertAgents: %v", err)
	}
	admin := model.Principal{UserID: "u-1", Name: "alice", PrincipalType: "human", ServerRole: "owner"}

	oRoot, _, _ := st.CreateNode(ctx, CreateNodeInput{
		NodeType: model.NodeTypeObjective, Title: "Company Root", AssigneeIDs: []string{"ag-root"},
	}, admin)
	oBranchA, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oRoot.ID, NodeType: model.NodeTypeObjective, Title: "Secret Branch A", AssigneeIDs: []string{"ag-a"},
	}, admin)
	oBranchB, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oRoot.ID, NodeType: model.NodeTypeObjective, Title: "Secret Branch B", AssigneeIDs: []string{"ag-b"},
	}, admin)
	oMovable, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oBranchA.ID, NodeType: model.NodeTypeObjective, Title: "Shared Service", AssigneeIDs: []string{"ag-m"},
	}, admin)

	// 1. Scoped move notifications: Branch A owner must not see Branch B title, and vice versa
	_, moveNotifs, err := st.UpdateNode(ctx, oMovable.ID, UpdateNodeInput{ParentID: &oBranchB.ID}, admin)
	if err != nil {
		t.Fatalf("UpdateNode move: %v", err)
	}
	if len(moveNotifs["ag-a"]) == 0 || !strings.Contains(moveNotifs["ag-a"][0], "moved out of") || strings.Contains(moveNotifs["ag-a"][0], "Secret Branch B") {
		t.Fatalf("ag-a move notification leaked opposite branch or wrong wording: %+v", moveNotifs["ag-a"])
	}
	if len(moveNotifs["ag-b"]) == 0 || !strings.Contains(moveNotifs["ag-b"][0], "moved under") || strings.Contains(moveNotifs["ag-b"][0], "Secret Branch A") {
		t.Fatalf("ag-b move notification leaked opposite branch or wrong wording: %+v", moveNotifs["ag-b"])
	}
	if len(moveNotifs["ag-root"]) == 0 || !strings.Contains(moveNotifs["ag-root"][0], "Secret Branch A") || !strings.Contains(moveNotifs["ag-root"][0], "Secret Branch B") {
		t.Fatalf("ag-root should see both branches in move delta: %+v", moveNotifs["ag-root"])
	}
	if len(moveNotifs["ag-m"]) == 0 || !strings.Contains(moveNotifs["ag-m"][0], "Secret Branch A") || !strings.Contains(moveNotifs["ag-m"][0], "Secret Branch B") {
		t.Fatalf("ag-m should see both branches in move delta: %+v", moveNotifs["ag-m"])
	}

	// 2. Preserve assignment metadata (AssignedByName, EffectiveUntil, RecentEvents) for nested directly assigned nodes
	deadline := "2026-12-31"
	objDeadline := "2026-11-30"
	krFocused, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID:       &oMovable.ID,
		NodeType:       model.NodeTypeKR,
		Title:          "Critical SLA",
		EffectiveUntil: &deadline,
		AssigneeIDs:    []string{"ag-root"},
	}, admin)
	assignRootAndM := []string{"ag-m", "ag-root"}
	_, _, _ = st.UpdateNode(ctx, oMovable.ID, UpdateNodeInput{
		EffectiveUntil: &objDeadline,
		AssigneeIDs:    &assignRootAndM,
	}, admin)

	// 3. Archiving intermediate oBranchB must keep active descendants (oMovable, krFocused) visible to ag-root
	archived := model.StatusArchived
	_, _, err = st.UpdateNode(ctx, oBranchB.ID, UpdateNodeInput{Status: &archived}, admin)
	if err != nil {
		t.Fatalf("archive oBranchB: %v", err)
	}
	objs, standalone, err := st.GetAgentOKRs(ctx, "ag-root", false)
	if err != nil || len(objs) != 1 || len(standalone) != 0 {
		t.Fatalf("GetAgentOKRs ag-root: err=%v objs=%d standalone=%d", err, len(objs), len(standalone))
	}
	var foundBranchB *model.AgentSubObjective
	for i := range objs[0].SubObjectives {
		if objs[0].SubObjectives[i].ID == oBranchB.ID {
			foundBranchB = &objs[0].SubObjectives[i]
		}
	}
	if foundBranchB == nil || foundBranchB.Status != model.StatusArchived || len(foundBranchB.SubObjectives) != 1 {
		t.Fatalf("expected archived intermediate oBranchB carrying active oMovable, got %+v", objs[0].SubObjectives)
	}
	nestedMovable := foundBranchB.SubObjectives[0]
	if !nestedMovable.AssignedToMe || nestedMovable.AssignedByName != "alice" || nestedMovable.EffectiveUntil == nil || *nestedMovable.EffectiveUntil != objDeadline || len(nestedMovable.RecentEvents) == 0 {
		t.Fatalf("expected nested assigned Objective metadata + EffectiveUntil preserved, got %+v", nestedMovable)
	}
	if len(nestedMovable.ActiveKRs) != 1 || nestedMovable.ActiveKRs[0].ID != krFocused.ID {
		t.Fatalf("expected krFocused under nestedMovable, got %+v", nestedMovable.ActiveKRs)
	}
	nestedKR := nestedMovable.ActiveKRs[0]
	if !nestedKR.Emphasized || nestedKR.AssignedByName != "alice" || nestedKR.EffectiveUntil == nil || *nestedKR.EffectiveUntil != deadline || len(nestedKR.RecentEvents) == 0 {
		t.Fatalf("expected nested emphasized KR metadata preserved, got %+v", nestedKR)
	}

	// 4. Deep nesting (>20 levels) must keep deeply nested assigned Objective visible
	parentID := oRoot.ID
	var deepLeafID string
	for i := 1; i <= 23; i++ {
		var assignees []string
		if i == 23 {
			assignees = []string{"ag-root"}
		}
		pid := parentID
		n, _, err := st.CreateNode(ctx, CreateNodeInput{
			ParentID:    &pid,
			NodeType:    model.NodeTypeObjective,
			Title:       "Deep Level",
			AssigneeIDs: assignees,
		}, admin)
		if err != nil {
			t.Fatalf("CreateNode deep level %d: %v", i, err)
		}
		parentID = n.ID
		if i == 23 {
			deepLeafID = n.ID
		}
	}
	objs, _, err = st.GetAgentOKRs(ctx, "ag-root", false)
	if err != nil {
		t.Fatalf("GetAgentOKRs deep: %v", err)
	}
	var findSub func(subs []model.AgentSubObjective, target string) *model.AgentSubObjective
	findSub = func(subs []model.AgentSubObjective, target string) *model.AgentSubObjective {
		for i := range subs {
			if subs[i].ID == target {
				return &subs[i]
			}
			if found := findSub(subs[i].SubObjectives, target); found != nil {
				return found
			}
		}
		return nil
	}
	deepFound := findSub(objs[0].SubObjectives, deepLeafID)
	if deepFound == nil || !deepFound.AssignedToMe {
		t.Fatalf("expected depth-23 assigned Objective %s to remain visible in subtree", deepLeafID)
	}

	// 5. Sanitize KR parent_changed history so moving a KR from Branch A -> Branch B does not leak Branch A to ag-b
	activeStatus := model.StatusActive
	_, _, _ = st.UpdateNode(ctx, oBranchB.ID, UpdateNodeInput{Status: &activeStatus}, admin)
	krMoved, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oBranchA.ID, NodeType: model.NodeTypeKR, Title: "Portable KR",
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode krMoved: %v", err)
	}
	assignB := []string{"ag-b"}
	_, _, err = st.UpdateNode(ctx, krMoved.ID, UpdateNodeInput{
		ParentID:    &oBranchB.ID,
		AssigneeIDs: &assignB,
	}, admin)
	if err != nil {
		t.Fatalf("move krMoved to oBranchB: %v", err)
	}
	bObjs, _, err := st.GetAgentOKRs(ctx, "ag-b", false)
	if err != nil || len(bObjs) != 1 || len(bObjs[0].ActiveKRs) != 1 {
		t.Fatalf("GetAgentOKRs ag-b: err=%v objs=%+v", err, bObjs)
	}
	for _, ev := range bObjs[0].ActiveKRs[0].RecentEvents {
		if strings.Contains(ev.Summary, "Secret Branch A") || strings.Contains(ev.DetailJSON, oBranchA.ID) || strings.Contains(ev.DetailJSON, "Secret Branch A") {
			t.Fatalf("ag-b KR recent event leaked opposite branch A: %+v", ev)
		}
	}
	for _, ev := range bObjs[0].RecentEvents {
		if strings.Contains(ev.DetailJSON, oBranchA.ID) {
			t.Fatalf("ag-b Objective child_added detail leaked opposite branch A ID: %+v", ev)
		}
	}

	// 6. Keep assigned Objective visible when a KR sits between two Objectives assigned to the same agent
	oUnderKR, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &krMoved.ID,
		NodeType:    model.NodeTypeObjective,
		Title:       "Objective Under KR",
		AssigneeIDs: []string{"ag-b"},
	}, admin)
	if err != nil {
		t.Fatalf("CreateNode oUnderKR: %v", err)
	}
	bObjs, _, err = st.GetAgentOKRs(ctx, "ag-b", false)
	if err != nil {
		t.Fatalf("GetAgentOKRs ag-b with KR-parented Objective: %v", err)
	}
	foundUnderKR := false
	for _, o := range bObjs {
		if o.Node.ID == oUnderKR.ID {
			foundUnderKR = true
		}
	}
	if !foundUnderKR {
		t.Fatalf("expected KR-parented assigned Objective %s to remain visible in AlignedObjectives, got %+v", oUnderKR.ID, bObjs)
	}

	// 7. Historical ancestor path strings must not leak after a parent Objective later moves into viewer's subtree
	oSubInA, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oBranchA.ID, NodeType: model.NodeTypeObjective, Title: "Transferable Sub",
	}, admin)
	oSubInAChild, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oSubInA.ID, NodeType: model.NodeTypeObjective, Title: "Transferable Child",
	}, admin)
	krInner, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oSubInA.ID, NodeType: model.NodeTypeKR, Title: "Inner KR", AssigneeIDs: []string{"ag-b"},
	}, admin)
	// Move krInner from oSubInA -> oSubInAChild while both still live under Secret Branch A
	_, _, err = st.UpdateNode(ctx, krInner.ID, UpdateNodeInput{ParentID: &oSubInAChild.ID}, admin)
	if err != nil {
		t.Fatalf("move krInner inside A: %v", err)
	}
	// Now move oSubInA (and its subtree) into Secret Branch B
	_, _, err = st.UpdateNode(ctx, oSubInA.ID, UpdateNodeInput{ParentID: &oBranchB.ID}, admin)
	if err != nil {
		t.Fatalf("move oSubInA into B: %v", err)
	}
	bObjs, _, err = st.GetAgentOKRs(ctx, "ag-b", false)
	if err != nil {
		t.Fatalf("GetAgentOKRs ag-b after subtree transfer: %v", err)
	}
	var findKR func(subs []model.AgentSubObjective, targetID string) *model.AgentKRBrief
	findKR = func(subs []model.AgentSubObjective, targetID string) *model.AgentKRBrief {
		for i := range subs {
			for j := range subs[i].ActiveKRs {
				if subs[i].ActiveKRs[j].ID == targetID {
					return &subs[i].ActiveKRs[j]
				}
			}
			if found := findKR(subs[i].SubObjectives, targetID); found != nil {
				return found
			}
		}
		return nil
	}
	innerKRView := findKR(bObjs[0].SubObjectives, krInner.ID)
	if innerKRView == nil {
		t.Fatalf("expected krInner inside ag-b's transferred subtree")
	}
	for _, ev := range innerKRView.RecentEvents {
		if strings.Contains(ev.Summary, "Secret Branch A") || strings.Contains(ev.DetailJSON, "Secret Branch A") || strings.Contains(ev.DetailJSON, oBranchA.ID) {
			t.Fatalf("transferred KR event leaked historical out-of-scope ancestor Branch A: %+v", ev)
		}
	}

	// 8. Assigned child Objective sorting before its assigned ancestor must still expand ancestor's other branches
	oAncestor, _, _ := st.CreateNode(ctx, CreateNodeInput{
		NodeType: model.NodeTypeObjective, Title: "Sort Ancestor", SortOrder: 100, AssigneeIDs: []string{"ag-m"},
	}, admin)
	oSortedChild, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oAncestor.ID, NodeType: model.NodeTypeObjective, Title: "Sort Child First", SortOrder: 1, AssigneeIDs: []string{"ag-m"},
	}, admin)
	oOtherBranch, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oAncestor.ID, NodeType: model.NodeTypeObjective, Title: "Sibling Owned Branch", SortOrder: 50,
	}, admin)
	krInternal, _, _ := st.CreateNode(ctx, CreateNodeInput{
		ParentID: &oOtherBranch.ID, NodeType: model.NodeTypeKR, Title: "Internal Move KR", AssigneeIDs: []string{"ag-m"},
	}, admin)
	_, _, err = st.UpdateNode(ctx, krInternal.ID, UpdateNodeInput{ParentID: &oSortedChild.ID}, admin)
	if err != nil {
		t.Fatalf("move krInternal between owned branches: %v", err)
	}
	mObjs, _, err := st.GetAgentOKRs(ctx, "ag-m", false)
	if err != nil {
		t.Fatalf("GetAgentOKRs ag-m: %v", err)
	}
	var internalKRView *model.AgentKRBrief
	for _, o := range mObjs {
		if o.Node.ID == oAncestor.ID {
			internalKRView = findKR(o.SubObjectives, krInternal.ID)
		}
	}
	if internalKRView == nil {
		t.Fatalf("expected krInternal in ag-m's oAncestor subtree")
	}
	sawBothOwnedParents := false
	for _, ev := range internalKRView.RecentEvents {
		if ev.EventType == model.EventParentChanged && strings.Contains(ev.Summary, "Sibling Owned Branch") && strings.Contains(ev.Summary, "Sort Child First") {
			sawBothOwnedParents = true
		}
	}
	if !sawBothOwnedParents {
		t.Fatalf("expected move between owned branches to preserve former parent in summary even when child sorts before ancestor, got %+v", internalKRView.RecentEvents)
	}
}

func TestGetHumanTreeAndToHumanNodeContracts(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "okr.db"))
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()
	admin := model.Principal{UserID: "u-owner", Name: "alice", PrincipalType: "human", ServerRole: "owner"}

	if err := st.UpsertAgents(ctx, []model.AgentCache{
		{AgentID: "ag-owner", AgentName: "owner-agent", DisplayName: "Owner Agent"},
		{AgentID: "ag-other", AgentName: "other-agent", DisplayName: "Other Agent"},
	}); err != nil {
		t.Fatalf("UpsertAgents: %v", err)
	}

	parentObj, _, err := st.CreateNode(ctx, CreateNodeInput{
		NodeType:    model.NodeTypeObjective,
		Title:       "Active Parent Objective",
		AssigneeIDs: []string{"ag-owner"},
	}, admin)
	if err != nil {
		t.Fatalf("create parentObj: %v", err)
	}
	kr, _, err := st.CreateNode(ctx, CreateNodeInput{
		ParentID:    &parentObj.ID,
		NodeType:    model.NodeTypeKR,
		Title:       "Completed Focus KR",
		AssigneeIDs: []string{"ag-owner"},
	}, admin)
	if err != nil {
		t.Fatalf("create kr: %v", err)
	}
	completed := model.StatusCompleted
	updatedKR, _, err := st.UpdateNode(ctx, kr.ID, UpdateNodeInput{Status: &completed}, admin)
	if err != nil {
		t.Fatalf("mark kr completed: %v", err)
	}

	humanKR, err := st.ToHumanNode(ctx, updatedKR)
	if err != nil {
		t.Fatalf("ToHumanNode: %v", err)
	}
	if len(humanKR.ParentOwnerIDs) != 1 || humanKR.ParentOwnerIDs[0] != "ag-owner" {
		t.Fatalf("expected ToHumanNode ParentOwnerIDs=[ag-owner], got %v", humanKR.ParentOwnerIDs)
	}
	if humanKR.LatestCheckins == nil || humanKR.Assignments == nil {
		t.Fatalf("expected non-nil slices on HumanOKRNode, got %+v", humanKR)
	}

	// GetHumanTree(completed) hides the active parent Objective but still hydrates parent_owner_ids.
	tree, err := st.GetHumanTree(ctx, string(model.StatusCompleted))
	if err != nil {
		t.Fatalf("GetHumanTree(completed): %v", err)
	}
	if len(tree) != 1 || tree[0].ID != kr.ID {
		t.Fatalf("expected completed KR as single root when parent is active, got %+v", tree)
	}
	if len(tree[0].ParentOwnerIDs) != 1 || tree[0].ParentOwnerIDs[0] != "ag-owner" {
		t.Fatalf("expected ParentOwnerIDs=[ag-owner] on filtered-out-parent KR, got %v", tree[0].ParentOwnerIDs)
	}

	// Root Objective gets non-nil empty parent_owner_ids slice.
	humanParent, err := st.ToHumanNode(ctx, parentObj)
	if err != nil {
		t.Fatalf("ToHumanNode(parent): %v", err)
	}
	if humanParent.ParentOwnerIDs == nil || len(humanParent.ParentOwnerIDs) != 0 {
		t.Fatalf("expected non-nil empty ParentOwnerIDs for root Objective, got %#v", humanParent.ParentOwnerIDs)
	}

	// ToHumanNodes handles empty slice and multi-node batches cleanly.
	emptyHuman, err := st.ToHumanNodes(ctx, nil)
	if err != nil || emptyHuman == nil || len(emptyHuman) != 0 {
		t.Fatalf("ToHumanNodes(nil) = %#v, err=%v", emptyHuman, err)
	}
	batch, err := st.ToHumanNodes(ctx, []*model.OKRNode{parentObj, updatedKR})
	if err != nil || len(batch) != 2 {
		t.Fatalf("ToHumanNodes(batch) = %d, err=%v", len(batch), err)
	}
	if len(batch[0].ParentOwnerIDs) != 0 || len(batch[1].ParentOwnerIDs) != 1 || batch[1].ParentOwnerIDs[0] != "ag-owner" {
		t.Fatalf("unexpected batch ParentOwnerIDs: parent=%v kr=%v", batch[0].ParentOwnerIDs, batch[1].ParentOwnerIDs)
	}
}
