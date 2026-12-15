package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
)

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requirePrincipal(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"principal": p,
		"can_edit":  p.CanEditOKR(),
	})
}

func (s *Server) handleContextCheck(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requirePrincipal(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":  true,
		"user_id":        p.UserID,
		"principal_type": p.PrincipalType,
		"name":           p.Name,
		"server_id":      p.ServerID,
		"server_role":    p.ServerRole,
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	ctx := r.Context()
	st, err := s.store.GetSettings(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	tree, err := s.store.GetHumanTree(ctx, string(model.StatusActive))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	flatActive, err := s.store.ListNodesFlat(ctx, string(model.StatusActive))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	recent, err := s.store.ListCheckins(ctx, store.CheckinFilter{Limit: 100})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	agents, err := s.store.ListAgentSummaries(ctx, st.OverdueHours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	var resp model.DashboardResponse
	resp.Tree = nonNilHumanNodes(tree)
	resp.RecentCheckins = nonNilCheckins(recent)
	resp.Agents = nonNilAgents(agents)

	for _, n := range flatActive {
		if n.NodeType == model.NodeTypeObjective {
			resp.Counts.ActiveObjectives++
		} else {
			resp.Counts.ActiveKRs++
		}
	}
	cutoff24h := time.Now().UTC().Add(-24 * time.Hour)
	for _, c := range recent {
		if ts, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil && ts.After(cutoff24h) {
			resp.Counts.CheckinsLast24h++
		}
	}
	for _, a := range agents {
		if a.ActiveObjectives+a.ActiveKRs > 0 {
			resp.Counts.AssignedAgents++
		}
		if a.OverdueCheckin {
			resp.Counts.OverdueAgents++
		}
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetTree(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "active"
	}
	tree, err := s.store.GetHumanTree(r.Context(), status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tree": nonNilHumanNodes(tree),
	})
}

type createNodeReq struct {
	ParentID           *string        `json:"parent_id"`
	NodeType           model.NodeType `json:"node_type"`
	Title              string         `json:"title"`
	Description        string         `json:"description"`
	Priority           model.Priority `json:"priority"`
	EffectiveUntil     *string        `json:"effective_until"`
	DriveIntervalHours *int           `json:"drive_interval_hours"`
	SortOrder          int            `json:"sort_order"`
	AssigneeIDs        []string       `json:"assignee_ids"`
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireEditor(w, r)
	if !ok {
		return
	}
	var req createNodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	node, notifications, err := s.store.CreateNode(r.Context(), store.CreateNodeInput{
		ParentID:           req.ParentID,
		NodeType:           req.NodeType,
		Title:              req.Title,
		Description:        req.Description,
		Priority:           req.Priority,
		EffectiveUntil:     req.EffectiveUntil,
		DriveIntervalHours: req.DriveIntervalHours,
		SortOrder:          req.SortOrder,
		AssigneeIDs:        req.AssigneeIDs,
	}, actor)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	if s.scheduler != nil && len(notifications) > 0 {
		s.scheduler.QueueNotifications(r.Context(), notifications, node.ID)
	}

	humanNode, err := s.store.ToHumanNode(r.Context(), node)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, humanNode)
}

type updateNodeReq struct {
	ParentID           *string           `json:"parent_id"`
	ClearParent        bool              `json:"clear_parent"`
	Title              *string           `json:"title"`
	Description        *string           `json:"description"`
	Priority           *model.Priority   `json:"priority"`
	Status             *model.NodeStatus `json:"status"`
	EffectiveUntil     *string           `json:"effective_until"`
	ClearEffective     bool              `json:"clear_effective"`
	DriveIntervalHours *int              `json:"drive_interval_hours"`
	ClearDriveInterval bool              `json:"clear_drive_interval"`
	SortOrder          *int              `json:"sort_order"`
	AssigneeIDs        *[]string         `json:"assignee_ids"`
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireEditor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	var req updateNodeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}

	node, notifications, err := s.store.UpdateNode(r.Context(), id, store.UpdateNodeInput{
		ParentID:           req.ParentID,
		ClearParent:        req.ClearParent,
		Title:              req.Title,
		Description:        req.Description,
		Priority:           req.Priority,
		Status:             req.Status,
		EffectiveUntil:     req.EffectiveUntil,
		ClearEffective:     req.ClearEffective,
		DriveIntervalHours: req.DriveIntervalHours,
		ClearDriveInterval: req.ClearDriveInterval,
		SortOrder:          req.SortOrder,
		AssigneeIDs:        req.AssigneeIDs,
	}, actor)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	if s.scheduler != nil && len(notifications) > 0 {
		s.scheduler.QueueNotifications(r.Context(), notifications, node.ID)
	}

	humanNode, err := s.store.ToHumanNode(r.Context(), node)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, humanNode)
}

func (s *Server) handleInsertParent(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireEditor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Title       string         `json:"title"`
		Description string         `json:"description"`
		Priority    model.Priority `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	parent, child, notifications, err := s.store.InsertParentObjective(r.Context(), id, req.Title, req.Description, req.Priority, actor)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.scheduler != nil && len(notifications) > 0 {
		s.scheduler.QueueNotifications(r.Context(), notifications, child.ID)
	}
	humanNodes, err := s.store.ToHumanNodes(r.Context(), []*model.OKRNode{parent, child})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"parent": humanNodes[0],
		"child":  humanNodes[1],
	})
}

func (s *Server) handleCopyParentKRs(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireEditor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	created, notifications, err := s.store.CopyParentKRs(r.Context(), id, actor)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.scheduler != nil && len(notifications) > 0 {
		s.scheduler.QueueNotifications(r.Context(), notifications, id)
	}
	humanCreated, err := s.store.ToHumanNodes(r.Context(), created)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"created_count": len(humanCreated),
		"created":       nonNilHumanNodes(humanCreated),
	})
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireEditor(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	notifications, err := s.store.DeleteNode(r.Context(), id, actor)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if s.scheduler != nil && len(notifications) > 0 {
		s.scheduler.QueueNotifications(r.Context(), notifications, id)
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleNodeCheckins(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListCheckins(r.Context(), store.CheckinFilter{NodeID: id, Limit: limit})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkins": nonNilCheckins(list)})
}

func (s *Server) handleNodeEvents(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListNodeEvents(r.Context(), id, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if list == nil {
		list = []model.NodeEvent{}
	}
	dispatches, err := s.store.ListNodeDispatchLogs(r.Context(), id, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if dispatches == nil {
		dispatches = []model.DispatchLog{}
	}
	pending := []model.NodePendingDispatch{}
	if s.scheduler != nil {
		pending = s.scheduler.PendingForNode(r.Context(), id)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":     list,
		"dispatches": dispatches,
		"pending":    pending,
	})
}

func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	st, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	agents, err := s.store.ListAgentSummaries(r.Context(), st.OverdueHours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": nonNilAgents(agents)})
}

func (s *Server) handleSyncAgents(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireEditor(w, r)
	if !ok {
		return
	}
	if s.raft == nil {
		writeError(w, http.StatusServiceUnavailable, "RAFT_NOT_CONFIGURED", "Raft client is not configured.")
		return
	}
	st, _ := s.store.GetSettings(r.Context())
	serverID := st.ServerID
	if serverID == "" {
		serverID = actor.ServerID
	}
	agents, err := s.raft.ListInstallationAgents(r.Context(), serverID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "SYNC_FAILED", err.Error())
		return
	}
	if err := s.store.UpsertAgents(r.Context(), agents); err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	summaries, err := s.store.ListAgentSummaries(r.Context(), st.OverdueHours)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"synced_count": len(agents),
		"agents":       nonNilAgents(summaries),
	})
}

func (s *Server) handleToggleAgentDailyDrive(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireEditor(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if err := s.store.SetAgentDailyDrive(r.Context(), id, req.Enabled); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agent_id": id, "daily_drive_enabled": req.Enabled})
}

func (s *Server) handleNudgeAgent(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireEditor(w, r); !ok {
		return
	}
	id := r.PathValue("id")
	if s.scheduler == nil {
		writeError(w, http.StatusServiceUnavailable, "SCHEDULER_UNAVAILABLE", "Scheduler unavailable.")
		return
	}
	if err := s.scheduler.NudgeAgent(r.Context(), id); err != nil {
		writeError(w, http.StatusBadGateway, "NUDGE_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "sent", "agent_id": id})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	st, err := s.store.GetSettings(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireEditor(w, r); !ok {
		return
	}
	var req model.AppSettings
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	st, err := s.store.UpdateSettings(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListDispatchLogs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	logs, err := s.store.ListDispatchLogs(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if logs == nil {
		logs = []model.DispatchLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handlePendingNotifications(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireHuman(w, r); !ok {
		return
	}
	if s.scheduler == nil {
		writeJSON(w, http.StatusOK, map[string]any{"pending_agents": 0, "pending_changes": 0, "seconds_remaining": 0})
		return
	}
	writeJSON(w, http.StatusOK, s.scheduler.PendingStatus())
}

func (s *Server) handleFlushNotifications(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireEditor(w, r); !ok {
		return
	}
	flushed := 0
	if s.scheduler != nil {
		flushed = s.scheduler.FlushNow(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{"flushed_agents": flushed})
}

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireEditor(w, r); !ok {
		return
	}
	snap, err := s.store.ExportJSON(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "EXPORT_FAILED", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="agent-alignment-export.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(snap)
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, "INVALID_ARG", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
	}
}

func nonNilHumanNodes(v []*model.HumanOKRNode) []*model.HumanOKRNode {
	if v == nil {
		return []*model.HumanOKRNode{}
	}
	return v
}

func nonNilCheckins(v []model.CheckinView) []model.CheckinView {
	if v == nil {
		return []model.CheckinView{}
	}
	return v
}

func nonNilAgents(v []model.AgentSummary) []model.AgentSummary {
	if v == nil {
		return []model.AgentSummary{}
	}
	return v
}
