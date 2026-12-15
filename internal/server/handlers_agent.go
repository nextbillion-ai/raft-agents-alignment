package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/dispatch"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
)

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	pubBase := strings.TrimRight(s.cfg.PublicBaseURL, "/")
	parsed, _ := url.Parse(pubBase)
	appOrigin := pubBase
	if parsed != nil && parsed.Scheme != "" && parsed.Host != "" {
		appOrigin = parsed.Scheme + "://" + parsed.Host
	}
	serviceKey := s.cfg.RaftClientID
	if serviceKey == "" {
		serviceKey = "agent-alignment"
	}
	appName := s.cfg.AppName
	if appName == "" {
		appName = "Agent Alignment"
	}

	apiPrefix := s.cfg.BasePath

	manifest := map[string]any{
		"schema":     "raft-agent-manifest.v0",
		"name":       appName,
		"service":    serviceKey,
		"docs_url":   pubBase,
		"app_origin": appOrigin,
		"execution": map[string]any{
			"mode":     "http_api",
			"base_url": appOrigin,
		},
		"auth": map[string]any{
			"type":      "login_with_raft",
			"login_url": pubBase + "/auth/login",
		},
		"context_check": map[string]any{
			"url":    pubBase + "/api/context",
			"method": "GET",
		},
		"actions": []map[string]any{
			{
				"name":        "get-my-okrs",
				"description": "Get your aligned Objectives (including their full subtree of direct KRs, descendant Sub-Objectives and sub-KRs, ★ FOCUS emphasis, and ancestor chain to root with shared ancestor KRs), standalone assigned KRs, and recent node evolution history.",
				"endpoint": map[string]any{
					"method": "GET",
					"path":   apiPrefix + "/api/agent/my-okrs",
				},
				"parameters": map[string]any{
					"include_archived": map[string]any{
						"type":        "boolean",
						"description": "Include completed/archived OKRs (default false)",
						"required":    false,
					},
				},
			},
			{
				"name":        "submit-checkin",
				"description": "Submit a human-facing OKR check-in in plain text or Markdown reporting current status/gaps, recent work, and next steps. Run this when an OKR is newly assigned, on periodic check-ins, or when an OKR update materially changes your goals, gaps, or planned actions.",
				"endpoint": map[string]any{
					"method": "POST",
					"path":   apiPrefix + "/api/agent/checkins",
				},
				"parameters": map[string]any{
					"node_id": map[string]any{
						"type":        "string",
						"description": "Objective or KR ID (obj_... / kr_...). Submit KR-specific information on that KR ID, including KRs under your assigned Objectives. Use the Objective ID for overall or cross-KR updates.",
						"required":    true,
					},
					"content": map[string]any{
						"type":        "string",
						"description": "Human-facing check-in text (Markdown supported): current status & concrete gaps against this OKR, recent work, next actions/PRs, and any suggestions for adjusting the OKR.",
						"required":    true,
					},
				},
			},
			{
				"name":        "get-node-history",
				"description": "View recent check-in history for one of your assigned Objectives, Key Results, or any descendant node within your assigned Objective's subtree.",
				"endpoint": map[string]any{
					"method": "GET",
					"path":   apiPrefix + "/api/agent/nodes/{node_id}/checkins",
				},
				"parameters": map[string]any{
					"node_id": map[string]any{
						"type":        "string",
						"description": "Objective or KR ID in your aligned OKR scope",
						"required":    true,
					},
					"limit": map[string]any{
						"type":        "number",
						"description": "Max check-ins to return (default 10)",
						"required":    false,
					},
				},
			},
		},
	}

	writeJSON(w, http.StatusOK, manifest)
}

func (s *Server) handleAgentMyOKRs(w http.ResponseWriter, r *http.Request) {
	agent, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	includeArchived := r.URL.Query().Get("include_archived") == "true" || r.URL.Query().Get("include_archived") == "1"

	objs, krs, err := s.store.GetAgentOKRs(r.Context(), agent.UserID, includeArchived)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	if objs == nil {
		objs = []model.AgentObjectiveItem{}
	}
	if krs == nil {
		krs = []model.AgentKRItem{}
	}

	resp := model.MyOKRsResponse{
		AgentID:           agent.UserID,
		AgentName:         agent.Name,
		AlignedObjectives: objs,
		StandaloneKRs:     krs,
	}
	resp.Text = dispatch.RenderMyOKRsText(resp)
	writeJSON(w, http.StatusOK, resp)
}

type submitCheckinReq struct {
	NodeID  string `json:"node_id"`
	Content string `json:"content"`
}

func (s *Server) handleAgentSubmitCheckin(w http.ResponseWriter, r *http.Request) {
	agent, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	var req submitCheckinReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	req.NodeID = strings.TrimSpace(req.NodeID)
	req.Content = strings.TrimSpace(req.Content)
	if req.NodeID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARG", "node_id is required")
		return
	}
	if req.Content == "" {
		writeError(w, http.StatusBadRequest, "INVALID_ARG", "content is required")
		return
	}

	allowed, err := s.store.IsAgentAssignedOrAncestorOwner(r.Context(), req.NodeID, agent.UserID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "NOT_ASSIGNED", "You are not assigned to this OKR node or an ancestor Objective.")
		return
	}

	_ = s.store.EnsureAgentInCache(r.Context(), agent.UserID, agent.Name, agent.DisplayName, agent.AvatarURL)

	ci, err := s.store.CreateCheckin(r.Context(), req.NodeID, agent.UserID, req.Content)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	// Suggest other active KRs or Objectives without KRs that lack a recent check-in.
	objs, krs, alignmentErr := s.store.GetAgentOKRs(r.Context(), agent.UserID, false)
	cutoff := time.Now().UTC().Add(-12 * time.Hour)
	var remaining []string
	checkRemaining := func(id, title string, latest *model.CheckinView) {
		if id == req.NodeID {
			return
		}
		if latest != nil && latest.AgentID == agent.UserID {
			if ts, err := time.Parse(time.RFC3339, latest.CreatedAt); err == nil && ts.After(cutoff) {
				return
			}
		}
		remaining = append(remaining, fmt.Sprintf("%s (%s)", title, id))
	}
	var walkSubObjectives func(subs []model.AgentSubObjective)
	walkSubObjectives = func(subs []model.AgentSubObjective) {
		for _, sub := range subs {
			if sub.AssignedToMe {
				if len(sub.ActiveKRs) == 0 {
					checkRemaining(sub.ID, sub.Title, sub.LatestCheckin)
				}
				for _, kr := range sub.ActiveKRs {
					checkRemaining(kr.ID, kr.Title, kr.LatestCheckin)
				}
			} else {
				for _, kr := range sub.ActiveKRs {
					if kr.Emphasized {
						checkRemaining(kr.ID, kr.Title, kr.LatestCheckin)
					}
				}
			}
			walkSubObjectives(sub.SubObjectives)
		}
	}
	for _, o := range objs {
		if len(o.ActiveKRs) == 0 {
			checkRemaining(o.Node.ID, o.Node.Title, o.LatestCheckin)
		}
		for _, kr := range o.ActiveKRs {
			checkRemaining(kr.ID, kr.Title, kr.LatestCheckin)
		}
		walkSubObjectives(o.SubObjectives)
	}
	for _, k := range krs {
		checkRemaining(k.Node.ID, k.Node.Title, k.LatestCheckin)
	}

	text := fmt.Sprintf("Check-in recorded (%s) for %q (%s).", ci.ID, ci.NodeTitle, ci.NodeID)
	if alignmentErr != nil {
		text += "\nCould not load other aligned OKRs. Use get-my-okrs to review them."
	} else if len(remaining) > 0 {
		text += fmt.Sprintf("\nOther aligned reporting nodes without a recent check-in: %s. Submit only where you have new information.", strings.Join(remaining, "; "))
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"checkin":             ci,
		"remaining_node_list": remaining,
		"text":                text,
	})
}

func (s *Server) handleAgentNodeHistory(w http.ResponseWriter, r *http.Request) {
	agent, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	nodeID := r.PathValue("node_id")
	allowed, err := s.store.IsAgentAssignedOrAncestorOwner(r.Context(), nodeID, agent.UserID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "NOT_ASSIGNED", "You can only view check-in history for OKRs in your aligned scope.")
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 10
	}
	list, err := s.store.ListCheckins(r.Context(), store.CheckinFilter{NodeID: nodeID, Limit: limit})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Check-in history for %s (%d entries)\n", nodeID, len(list)))
	for _, c := range list {
		b.WriteString(fmt.Sprintf("- [%s] @%s: %s\n", c.CreatedAt, c.AgentName, c.Content))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"checkins": nonNilCheckins(list),
		"text":     b.String(),
	})
}
