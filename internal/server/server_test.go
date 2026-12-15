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
	var oEng model.OKRNode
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
	var oGeo model.OKRNode
	_ = json.Unmarshal(rGeo.Body.Bytes(), &oGeo)

	rNCC := doReq(http.MethodPost, "/okr/api/nodes", adminHdr, map[string]any{
		"parent_id":    oEng.ID,
		"node_type":    "objective",
		"title":        "提高NCC工程质量",
		"priority":     "p1",
		"assignee_ids": []string{"ag-ncc"},
	})
	var oNCC model.OKRNode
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
	var nccKR model.OKRNode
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
