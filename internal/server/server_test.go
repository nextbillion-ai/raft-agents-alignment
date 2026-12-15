package server

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/auth"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/dispatch"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/raftclient"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/webdist"
)

type noopSender struct{}

func (noopSender) SendAgentEvent(ctx context.Context, serverSlug, serverID, agentName, kind, summary, externalEventID string) error {
	return nil
}
func (noopSender) ListInstallationAgents(ctx context.Context, serverID string) ([]model.AgentCache, error) {
	return []model.AgentCache{
		{AgentID: "ag-geo", AgentName: "GeofenceEngineer", DisplayName: "GeofenceEngineer"},
		{AgentID: "ag-ncc", AgentName: "NCCEngineer", DisplayName: "NCCEngineer"},
	}, nil
}

func TestEndToEndV2ServerRBACAndAgentWorkflow(t *testing.T) {
	cfg := config.Config{
		BasePath:      "/okr",
		AppName:       "Agent Alignment",
		PublicBaseURL: "https://alignment.example.com/okr",
		RaftClientID:  "agent-alignment",
		SessionSecret: "test-secret",
		DevAuthBypass: true,
	}
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	rc := raftclient.New(cfg)
	authMgr := auth.NewManager(cfg, rc, st)
	sched := dispatch.NewScheduler(cfg, st, noopSender{})
	srv, err := New(cfg, st, authMgr, noopSender{}, sched)
	if err != nil {
		t.Fatalf("New server: %v", err)
	}

	adminHdr := `{"user_id":"u-owner","principal_type":"human","name":"alice","display_name":"Alice","server_id":"s1","server_role":"owner"}`
	memberHdr := `{"user_id":"u-mem","principal_type":"human","name":"arnav","display_name":"Arnav","server_id":"s1","server_role":"member"}`
	geoAgentHdr := `{"user_id":"ag-geo","principal_type":"agent","name":"GeofenceEngineer","display_name":"GeofenceEngineer","server_id":"s1","server_role":"member"}`
	nccAgentHdr := `{"user_id":"ag-ncc","principal_type":"agent","name":"NCCEngineer","display_name":"NCCEngineer","server_id":"s1","server_role":"member"}`

	doReq := func(method, path, hdr string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if hdr != "" {
			req.Header.Set("X-Dev-Principal", hdr)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}

	// 1. Public manifest exposes 3 actions (no get-okr-tree)
	rr := doReq(http.MethodGet, "/okr/.well-known/raft-agent-manifest.json", "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("manifest status=%d body=%s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), "get-okr-tree") {
		t.Fatalf("manifest must not expose get-okr-tree: %s", rr.Body.String())
	}

	// 2. Sync agents (owner allowed, member forbidden)
	if r := doReq(http.MethodPost, "/okr/api/agents/sync", memberHdr, nil); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for member sync, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/okr/api/agents/sync", adminHdr, nil); r.Code != http.StatusOK {
		t.Fatalf("expected 200 for owner sync, got %d: %s", r.Code, r.Body.String())
	}

	// 3. Create Objectives & KRs, test insert-parent & copy-parent-krs
	rEng := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"node_type": "objective",
		"title":     "提高工程质量",
		"priority":  "p1",
	})
	if rEng.Code != http.StatusCreated {
		t.Fatalf("create oEng status=%d body=%s", rEng.Code, rEng.Body.String())
	}
	var oEng model.HumanOKRNode
	_ = json.Unmarshal(rEng.Body.Bytes(), &oEng)

	_ = doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id": oEng.ID,
		"node_type": "kr",
		"title":     "单元测试覆盖度达到100%",
		"priority":  "p1",
	})

	rGeo := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id":    oEng.ID,
		"node_type":    "objective",
		"title":        "提高Geofence工程质量",
		"priority":     "p1",
		"assignee_ids": []string{"ag-geo"},
	})
	var oGeo model.HumanOKRNode
	_ = json.Unmarshal(rGeo.Body.Bytes(), &oGeo)

	rNCC := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id":    oEng.ID,
		"node_type":    "objective",
		"title":        "提高NCC工程质量",
		"priority":     "p1",
		"assignee_ids": []string{"ag-ncc"},
	})
	var oNCC model.HumanOKRNode
	_ = json.Unmarshal(rNCC.Body.Bytes(), &oNCC)

	rIns := doReq(http.MethodPost, "/okr/api/nodes/"+oEng.ID+"/insert-parent", adminHdr, map[string]any{
		"title":    "提高产品质量",
		"priority": "p0",
	})
	if rIns.Code != http.StatusCreated {
		t.Fatalf("insert-parent status=%d body=%s", rIns.Code, rIns.Body.String())
	}

	rCopy := doReq(http.MethodPost, "/okr/api/nodes/"+oGeo.ID+"/copy-parent-krs", adminHdr, nil)
	if rCopy.Code != http.StatusCreated {
		t.Fatalf("copy-parent-krs status=%d body=%s", rCopy.Code, rCopy.Body.String())
	}

	// 4. Geo agent calls get-my-okrs -> sees own tree + ancestors, NEVER sees NCC sibling
	rMy := doReq(http.MethodGet, "/okr/api/agent/my-okrs", geoAgentHdr, nil)
	if rMy.Code != http.StatusOK {
		t.Fatalf("get-my-okrs status=%d body=%s", rMy.Code, rMy.Body.String())
	}
	var myResp model.MyOKRsResponse
	_ = json.Unmarshal(rMy.Body.Bytes(), &myResp)
	if len(myResp.AlignedObjectives) != 1 || len(myResp.AlignedObjectives[0].ActiveKRs) != 1 {
		t.Fatalf("unexpected get-my-okrs response: %+v", myResp)
	}
	if strings.Contains(myResp.Text, "NCC") {
		t.Fatalf("get-my-okrs leaked unassigned sibling NCC:\n%s", myResp.Text)
	}

	// 5. Geo agent cannot read NCC's check-in history (403)
	if rHist := doReq(http.MethodGet, "/okr/api/agent/nodes/"+oNCC.ID+"/checkins", geoAgentHdr, nil); rHist.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when reading unassigned sibling history, got %d", rHist.Code)
	}

	// 6. Submit free-text Markdown check-in
	rCI := doReq(http.MethodPost, "/okr/api/agent/checkins", geoAgentHdr, map[string]any{
		"node_id": oGeo.ID,
		"content": "当前 Geofence API 单测覆盖率 72%，缺少 webhook 集成测试。准备开 PR #42 补齐。",
	})
	if rCI.Code != http.StatusCreated {
		t.Fatalf("submit checkin status=%d body=%s", rCI.Code, rCI.Body.String())
	}

	kr := myResp.AlignedObjectives[0].ActiveKRs[0]
	if body := rCI.Body.String(); !strings.Contains(body, kr.ID) {
		t.Fatalf("Objective check-in should leave the child KR available for a separate update: %s", body)
	}

	rKR := doReq(http.MethodPost, "/okr/api/agent/checkins", geoAgentHdr, map[string]any{
		"node_id": kr.ID,
		"content": "单测覆盖率 72%。",
	})
	var krResponse struct {
		Checkin   model.CheckinView `json:"checkin"`
		Remaining []string          `json:"remaining_node_list"`
	}
	if rKR.Code != http.StatusCreated || json.Unmarshal(rKR.Body.Bytes(), &krResponse) != nil {
		t.Fatalf("KR check-in failed: status=%d body=%s", rKR.Code, rKR.Body.String())
	}
	if krResponse.Checkin.NodeID != kr.ID || len(krResponse.Remaining) != 0 {
		t.Fatalf("KR update should be filed on the KR with no follow-up on its parent: %s", rKR.Body.String())
	}

	rNCCFirstKR := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id": oNCC.ID,
		"node_type": "kr",
		"title":     "降低回归率",
		"priority":  "p1",
	})
	var nccKR model.HumanOKRNode
	if rNCCFirstKR.Code != http.StatusCreated || json.Unmarshal(rNCCFirstKR.Body.Bytes(), &nccKR) != nil {
		t.Fatalf("create NCC KR: status=%d body=%s", rNCCFirstKR.Code, rNCCFirstKR.Body.String())
	}
	rNCCCheckin := doReq(http.MethodPost, "/okr/api/agent/checkins", nccAgentHdr, map[string]any{
		"node_id": nccKR.ID,
		"content": "已记录基线。",
	})
	if rNCCCheckin.Code != http.StatusCreated || strings.Contains(rNCCCheckin.Body.String(), oNCC.ID) {
		t.Fatalf("a KR check-in should not prompt for an Objective with no prior check-in: %s", rNCCCheckin.Body.String())
	}

	// 7. Human can read node events & dashboard
	rEv := doReq(http.MethodGet, "/okr/api/nodes/"+oEng.ID+"/events", memberHdr, nil)
	if rEv.Code != http.StatusOK || !strings.Contains(rEv.Body.String(), "parent_changed") {
		t.Fatalf("node events unexpected: status=%d body=%s", rEv.Code, rEv.Body.String())
	}
	rDash := doReq(http.MethodGet, "/okr/api/dashboard", memberHdr, nil)
	if rDash.Code != http.StatusOK {
		t.Fatalf("dashboard status=%d body=%s", rDash.Code, rDash.Body.String())
	}
	var dash model.DashboardResponse
	_ = json.Unmarshal(rDash.Body.Bytes(), &dash)
	if dash.Counts.CheckinsLast24h != 3 || dash.Counts.AssignedAgents != 2 {
		t.Fatalf("unexpected dashboard counts: %+v", dash.Counts)
	}

	// 8. Parent Objective owner sees full subtree (all child Objectives & KRs), can inspect descendant history,
	//    and is not nagged to submit check-ins for delegated child-Objective KRs.
	leadAgentHdr := `{"user_id":"ag-lead","principal_type":"agent","name":"EngLead","display_name":"EngLead","server_id":"s1","server_role":"member"}`
	rAssignLead := doReq(http.MethodPatch, "/okr/api/nodes/"+oEng.ID, adminHdr, map[string]any{
		"assignee_ids": []string{"ag-lead"},
	})
	if rAssignLead.Code != http.StatusOK {
		t.Fatalf("assign lead to oEng: status=%d body=%s", rAssignLead.Code, rAssignLead.Body.String())
	}
	rLeadOKRs := doReq(http.MethodGet, "/okr/api/agent/my-okrs", leadAgentHdr, nil)
	if rLeadOKRs.Code != http.StatusOK {
		t.Fatalf("lead get-my-okrs status=%d body=%s", rLeadOKRs.Code, rLeadOKRs.Body.String())
	}
	var leadResp model.MyOKRsResponse
	if err := json.Unmarshal(rLeadOKRs.Body.Bytes(), &leadResp); err != nil {
		t.Fatalf("unmarshal lead my-okrs: %v", err)
	}
	if len(leadResp.AlignedObjectives) != 1 || len(leadResp.AlignedObjectives[0].SubObjectives) != 2 {
		t.Fatalf("expected 1 aligned Objective with 2 sub-Objectives for lead, got %+v", leadResp.AlignedObjectives)
	}
	if !strings.Contains(leadResp.Text, "提高Geofence工程质量") || !strings.Contains(leadResp.Text, "提高NCC工程质量") || !strings.Contains(leadResp.Text, "降低回归率") {
		t.Fatalf("expected full subtree in lead my-okrs text:\n%s", leadResp.Text)
	}
	if rLeadHist := doReq(http.MethodGet, "/okr/api/agent/nodes/"+nccKR.ID+"/checkins", leadAgentHdr, nil); rLeadHist.Code != http.StatusOK || !strings.Contains(rLeadHist.Body.String(), "已记录基线") {
		t.Fatalf("lead should read descendant KR check-in history: status=%d body=%s", rLeadHist.Code, rLeadHist.Body.String())
	}
	// Check in on oEng's own direct KR -> remaining must NOT include delegated child-Objective KRs (kr, nccKR)
	engDirectKR := leadResp.AlignedObjectives[0].ActiveKRs[0]
	rLeadCI := doReq(http.MethodPost, "/okr/api/agent/checkins", leadAgentHdr, map[string]any{
		"node_id": engDirectKR.ID,
		"content": "整体单测规范已下发。",
	})
	var leadCIResp struct {
		Remaining []string `json:"remaining_node_list"`
	}
	if rLeadCI.Code != http.StatusCreated || json.Unmarshal(rLeadCI.Body.Bytes(), &leadCIResp) != nil {
		t.Fatalf("lead checkin failed: status=%d body=%s", rLeadCI.Code, rLeadCI.Body.String())
	}
	if len(leadCIResp.Remaining) != 0 {
		t.Fatalf("lead should not be nagged for delegated sub-Objective KRs, got remaining=%+v", leadCIResp.Remaining)
	}
}

func TestGzipAndAssetCacheHeaders(t *testing.T) {
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	cfg := config.Config{
		PublicBaseURL: "https://example.test/okr",
		BasePath:      "/okr",
		SessionSecret: "test-secret",
	}
	rc := raftclient.New(cfg)
	authMgr := auth.NewManager(cfg, rc, st)
	sched := dispatch.NewScheduler(cfg, st, noopSender{})
	srv, err := New(cfg, st, authMgr, noopSender{}, sched)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	// 1. Index HTML gets gzip + Cache-Control: no-cache
	req := httptest.NewRequest(http.MethodGet, "/okr/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("index status=%d", rec.Code)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", rec.Header().Get("Content-Encoding"))
	}
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("expected no-cache on index.html, got %q", rec.Header().Get("Cache-Control"))
	}
	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	decoded, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || !strings.Contains(string(decoded), "<div id=\"root\">") {
		t.Fatalf("unexpected decoded index html: err=%v body=%q", err, string(decoded))
	}

	// 2. Hashed JS asset gets gzip + immutable cache
	distFS, err := webdist.FS()
	if err != nil {
		t.Fatalf("webdist.FS: %v", err)
	}
	entries, err := fs.ReadDir(distFS, "assets")
	if err != nil {
		t.Fatalf("ReadDir assets: %v", err)
	}
	var jsAsset string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".js") {
			jsAsset = "/okr/assets/" + e.Name()
			break
		}
	}
	if jsAsset == "" {
		t.Fatalf("no .js asset found in dist/assets")
	}

	reqJS := httptest.NewRequest(http.MethodGet, jsAsset, nil)
	reqJS.Header.Set("Accept-Encoding", "gzip")
	recJS := httptest.NewRecorder()
	srv.ServeHTTP(recJS, reqJS)
	if recJS.Code != http.StatusOK {
		t.Fatalf("js asset status=%d", recJS.Code)
	}
	if recJS.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip on js asset, got %q", recJS.Header().Get("Content-Encoding"))
	}
	if !strings.Contains(recJS.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("expected immutable Cache-Control on js asset, got %q", recJS.Header().Get("Cache-Control"))
	}
	if recJS.Body.Len() > 350*1024 {
		t.Fatalf("expected gzipped js < 350KB, got %d bytes", recJS.Body.Len())
	}
}

func TestHumanAndAgentNodeDTOContracts(t *testing.T) {
	cfg := config.Config{
		BasePath:      "/okr",
		AppName:       "Agent Alignment",
		PublicBaseURL: "https://alignment.example.com/okr",
		RaftClientID:  "agent-alignment",
		SessionSecret: "test-secret",
		DevAuthBypass: true,
	}
	st, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer st.Close()

	rc := raftclient.New(cfg)
	authMgr := auth.NewManager(cfg, rc, st)
	sched := dispatch.NewScheduler(cfg, st, noopSender{})
	srv, err := New(cfg, st, authMgr, noopSender{}, sched)
	if err != nil {
		t.Fatalf("New server: %v", err)
	}

	adminHdr := `{"user_id":"u-owner","principal_type":"human","name":"alice","display_name":"Alice","server_id":"s1","server_role":"owner"}`
	geoAgentHdr := `{"user_id":"ag-geo","principal_type":"agent","name":"GeofenceEngineer","display_name":"GeofenceEngineer","server_id":"s1","server_role":"member"}`
	nccAgentHdr := `{"user_id":"ag-ncc","principal_type":"agent","name":"NCCEngineer","display_name":"NCCEngineer","server_id":"s1","server_role":"member"}`

	doReq := func(method, path, hdr string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		if hdr != "" {
			req.Header.Set("X-Dev-Principal", hdr)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rr := httptest.NewRecorder()
		srv.ServeHTTP(rr, req)
		return rr
	}

	if r := doReq(http.MethodPost, "/okr/api/agents/sync", adminHdr, nil); r.Code != http.StatusOK {
		t.Fatalf("sync agents: status=%d body=%s", r.Code, r.Body.String())
	}

	// 1. Create parent Objective and a child Objective with optional clearable fields populated.
	rParent := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"node_type":    "objective",
		"title":        "Parent Objective",
		"priority":     "p1",
		"assignee_ids": []string{"ag-geo"},
	})
	if rParent.Code != http.StatusCreated {
		t.Fatalf("create parent: status=%d body=%s", rParent.Code, rParent.Body.String())
	}
	var parent model.HumanOKRNode
	_ = json.Unmarshal(rParent.Body.Bytes(), &parent)

	rChild := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id":            parent.ID,
		"node_type":            "objective",
		"title":                "Child Objective",
		"priority":             "p1",
		"effective_until":      "2026-12-31",
		"drive_interval_hours": 24,
		"assignee_ids":         []string{"ag-geo", "ag-ncc"},
	})
	if rChild.Code != http.StatusCreated {
		t.Fatalf("create child: status=%d body=%s", rChild.Code, rChild.Body.String())
	}
	var child model.HumanOKRNode
	_ = json.Unmarshal(rChild.Body.Bytes(), &child)

	// 2. Clear parent_id, effective_until, drive_interval_hours, and assignee_ids via PATCH.
	//    The HumanOKRNode response must explicitly serialize null / [] / 0 instead of omitting keys.
	rCleared := doReq(http.MethodPatch, "/okr/api/nodes/"+child.ID, adminHdr, map[string]any{
		"clear_parent":         true,
		"clear_effective":      true,
		"clear_drive_interval": true,
		"assignee_ids":         []string{},
	})
	if rCleared.Code != http.StatusOK {
		t.Fatalf("clear child fields: status=%d body=%s", rCleared.Code, rCleared.Body.String())
	}
	var clearedRaw map[string]any
	if err := json.Unmarshal(rCleared.Body.Bytes(), &clearedRaw); err != nil {
		t.Fatalf("unmarshal cleared raw: %v", err)
	}
	for _, nullKey := range []string{"parent_id", "effective_until", "drive_interval_hours", "latest_checkin"} {
		val, exists := clearedRaw[nullKey]
		if !exists || val != nil {
			t.Fatalf("expected explicit %q: null in HumanOKRNode PATCH response, exists=%v val=%#v body=%s", nullKey, exists, val, rCleared.Body.String())
		}
	}
	for _, emptySliceKey := range []string{"assignments", "parent_owner_ids", "latest_checkins"} {
		val, exists := clearedRaw[emptySliceKey]
		sliceVal, ok := val.([]any)
		if !exists || !ok || len(sliceVal) != 0 {
			t.Fatalf("expected explicit %q: [] in HumanOKRNode PATCH response, exists=%v val=%#v body=%s", emptySliceKey, exists, val, rCleared.Body.String())
		}
	}
	if countVal, exists := clearedRaw["checkin_count"]; !exists || countVal != float64(0) {
		t.Fatalf("expected explicit checkin_count: 0, exists=%v val=%#v", exists, countVal)
	}
	if _, hasChildren := clearedRaw["children"]; hasChildren {
		t.Fatalf("single-node PATCH response must omit children, got %s", rCleared.Body.String())
	}

	// 3. Completed KR under active parent Objective retains parent_owner_ids in GET /api/tree?status=completed.
	rKR := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id":    parent.ID,
		"node_type":    "kr",
		"title":        "Standalone & Focus KR",
		"priority":     "p1",
		"assignee_ids": []string{"ag-geo", "ag-ncc"},
	})
	if rKR.Code != http.StatusCreated {
		t.Fatalf("create KR: status=%d body=%s", rKR.Code, rKR.Body.String())
	}
	var kr model.HumanOKRNode
	_ = json.Unmarshal(rKR.Body.Bytes(), &kr)

	// Both agents submit check-ins on the KR so we can verify agent DTO isolation too.
	if r := doReq(http.MethodPost, "/okr/api/agent/checkins", geoAgentHdr, map[string]any{
		"node_id": kr.ID,
		"content": "Geo private progress note",
	}); r.Code != http.StatusCreated {
		t.Fatalf("geo checkin: status=%d body=%s", r.Code, r.Body.String())
	}
	if r := doReq(http.MethodPost, "/okr/api/agent/checkins", nccAgentHdr, map[string]any{
		"node_id": kr.ID,
		"content": "NCC standalone progress note",
	}); r.Code != http.StatusCreated {
		t.Fatalf("ncc checkin: status=%d body=%s", r.Code, r.Body.String())
	}

	// 4. Verify GET /api/agent/my-okrs uses allow-listed AgentNodeBrief for BOTH aligned_objectives and standalone_krs.
	allowedAgentNodeKeys := map[string]bool{
		"id":              true,
		"node_type":       true,
		"title":           true,
		"description":     true,
		"priority":        true,
		"status":          true,
		"effective_until": true,
		"created_at":      true,
		"updated_at":      true,
	}
	assertAgentNodeBriefKeys := func(label string, raw map[string]any) {
		t.Helper()
		for k := range raw {
			if !allowedAgentNodeKeys[k] {
				t.Fatalf("%s leaked unexpected key %q into agent node JSON: %#v", label, k, raw)
			}
		}
	}

	rGeoMy := doReq(http.MethodGet, "/okr/api/agent/my-okrs", geoAgentHdr, nil)
	if rGeoMy.Code != http.StatusOK {
		t.Fatalf("geo my-okrs: status=%d body=%s", rGeoMy.Code, rGeoMy.Body.String())
	}
	var geoMyRaw struct {
		AlignedObjectives []struct {
			Node map[string]any `json:"node"`
		} `json:"aligned_objectives"`
	}
	if err := json.Unmarshal(rGeoMy.Body.Bytes(), &geoMyRaw); err != nil || len(geoMyRaw.AlignedObjectives) != 1 {
		t.Fatalf("unexpected geo my-okrs payload: err=%v body=%s", err, rGeoMy.Body.String())
	}
	assertAgentNodeBriefKeys("aligned_objectives[0].node", geoMyRaw.AlignedObjectives[0].Node)

	rNCCMy := doReq(http.MethodGet, "/okr/api/agent/my-okrs", nccAgentHdr, nil)
	if rNCCMy.Code != http.StatusOK {
		t.Fatalf("ncc my-okrs: status=%d body=%s", rNCCMy.Code, rNCCMy.Body.String())
	}
	if strings.Contains(rNCCMy.Body.String(), "Geo private progress note") {
		t.Fatalf("standalone KR agent response leaked another agent's check-in: %s", rNCCMy.Body.String())
	}
	var nccMyRaw struct {
		StandaloneKRs []struct {
			Node map[string]any `json:"node"`
		} `json:"standalone_krs"`
	}
	if err := json.Unmarshal(rNCCMy.Body.Bytes(), &nccMyRaw); err != nil || len(nccMyRaw.StandaloneKRs) != 1 {
		t.Fatalf("unexpected ncc my-okrs payload: err=%v body=%s", err, rNCCMy.Body.String())
	}
	assertAgentNodeBriefKeys("standalone_krs[0].node", nccMyRaw.StandaloneKRs[0].Node)

	// Mark KR completed and check GET /api/tree?status=completed preserves parent_owner_ids.
	if r := doReq(http.MethodPatch, "/okr/api/nodes/"+kr.ID, adminHdr, map[string]any{
		"status": "completed",
	}); r.Code != http.StatusOK {
		t.Fatalf("complete KR: status=%d body=%s", r.Code, r.Body.String())
	}
	rCompletedTree := doReq(http.MethodGet, "/okr/api/tree?status=completed", adminHdr, nil)
	if rCompletedTree.Code != http.StatusOK {
		t.Fatalf("completed tree: status=%d body=%s", rCompletedTree.Code, rCompletedTree.Body.String())
	}
	var completedTreeResp struct {
		Tree []model.HumanOKRNode `json:"tree"`
	}
	if err := json.Unmarshal(rCompletedTree.Body.Bytes(), &completedTreeResp); err != nil || len(completedTreeResp.Tree) != 1 {
		t.Fatalf("unexpected completed tree: err=%v body=%s", err, rCompletedTree.Body.String())
	}
	if len(completedTreeResp.Tree[0].ParentOwnerIDs) != 1 || completedTreeResp.Tree[0].ParentOwnerIDs[0] != "ag-geo" {
		t.Fatalf("expected parent_owner_ids=[ag-geo] on completed KR, got %v", completedTreeResp.Tree[0].ParentOwnerIDs)
	}

	// 5. Backup export keeps internal OKRNode schema without human-only parent_owner_ids.
	rExport := doReq(http.MethodGet, "/okr/api/backup/export", adminHdr, nil)
	if rExport.Code != http.StatusOK {
		t.Fatalf("backup export: status=%d body=%s", rExport.Code, rExport.Body.String())
	}
	if strings.Contains(rExport.Body.String(), "parent_owner_ids") {
		t.Fatalf("backup export should not contain human UI field parent_owner_ids: %s", rExport.Body.String())
	}
}
