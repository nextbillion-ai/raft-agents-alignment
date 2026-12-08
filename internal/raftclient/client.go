package raftclient

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
)

type EventSender interface {
	SendAgentEvent(ctx context.Context, serverSlug, serverID, agentName, kind, summary, externalEventID string) error
	ListInstallationAgents(ctx context.Context, serverID string) ([]model.AgentCache, error)
}

type Client struct {
	cfg  config.Config
	http *http.Client
}

func New(cfg config.Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

func (c *Client) Configured() bool {
	return c.cfg.RaftClientID != "" && c.cfg.RaftClientSecret != ""
}

func (c *Client) basicAuthHeader() string {
	raw := c.cfg.RaftClientID + ":" + c.cfg.RaftClientSecret
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(raw))
}

type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	IDToken     string `json:"id_token"`
	Scope       string `json:"scope"`
}

// ExchangeAuthCode exchanges an OAuth authorization code for an access token.
// IMPORTANT: codeVerifier MUST be empty (omitted from JSON) for Agent CLI handoffs without PKCE.
func (c *Client) ExchangeAuthCode(ctx context.Context, code, redirectURI, codeVerifier string) (*TokenResponse, error) {
	body := map[string]any{
		"grant_type": "authorization_code",
		"code":       code,
	}
	if redirectURI != "" {
		body["redirect_uri"] = redirectURI
	}
	if codeVerifier != "" {
		body["code_verifier"] = codeVerifier
	}
	var out TokenResponse
	if err := c.doJSON(ctx, http.MethodPost, c.cfg.RaftAPIBaseURL+"/api/oauth/token", c.basicAuthHeader(), body, &out); err != nil {
		return nil, fmt.Errorf("exchange auth code: %w", err)
	}
	return &out, nil
}

// ExchangeAgentRequest exchanges an agent request_id (with optional resource binding).
func (c *Client) ExchangeAgentRequest(ctx context.Context, requestID, resource string) (*TokenResponse, error) {
	body := map[string]any{
		"grant_type": "urn:slock:grant-type:agent_request",
		"request_id": requestID,
	}
	if resource != "" {
		body["resource"] = resource
	}
	var out TokenResponse
	if err := c.doJSON(ctx, http.MethodPost, c.cfg.RaftAPIBaseURL+"/api/oauth/token", c.basicAuthHeader(), body, &out); err != nil {
		return nil, fmt.Errorf("exchange agent request: %w", err)
	}
	return &out, nil
}

type rawUserInfo struct {
	Sub           string `json:"sub"`
	ID            string `json:"id"`
	PrincipalType string `json:"principal_type"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	PreferredName string `json:"preferred_username"`
	DisplayName   string `json:"display_name"`
	Picture       string `json:"picture"`
	AvatarURL     string `json:"avatar_url"`
	ServerID      string `json:"server_id"`
	ServerSlug    string `json:"server_slug"`
	ServerRole    string `json:"server_role"`
}

type ServerInfo struct {
	ID       string `json:"id"`
	ServerID string `json:"server_id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
}

func (c *Client) GetUserInfo(ctx context.Context, accessToken string) (*model.Principal, error) {
	var raw rawUserInfo
	if err := c.doJSON(ctx, http.MethodGet, c.cfg.RaftAPIBaseURL+"/api/oauth/userinfo", "Bearer "+accessToken, nil, &raw); err != nil {
		return nil, fmt.Errorf("get userinfo: %w", err)
	}
	uid := firstNonEmpty(raw.Sub, raw.ID)
	ptype := firstNonEmpty(raw.PrincipalType, raw.Type, "human")
	name := firstNonEmpty(raw.PreferredName, raw.Name, raw.DisplayName, uid)
	disp := firstNonEmpty(raw.DisplayName, raw.Name, name)
	avatar := NormalizeAvatarURL(firstNonEmpty(raw.AvatarURL, raw.Picture), c.cfg.RaftAPIBaseURL)

	return &model.Principal{
		UserID:        uid,
		PrincipalType: ptype,
		Name:          name,
		DisplayName:   disp,
		AvatarURL:     avatar,
		ServerID:      raw.ServerID,
		ServerSlug:    raw.ServerSlug,
		ServerRole:    raw.ServerRole,
	}, nil
}

func (c *Client) GetServerInfo(ctx context.Context, accessToken string) (*ServerInfo, error) {
	var out ServerInfo
	if err := c.doJSON(ctx, http.MethodGet, c.cfg.RaftAPIBaseURL+"/api/oauth/serverinfo", "Bearer "+accessToken, nil, &out); err != nil {
		return nil, fmt.Errorf("get serverinfo: %w", err)
	}
	if out.ID == "" {
		out.ID = out.ServerID
	}
	return &out, nil
}

// ListInstallationAgents syncs all active agents from the target Raft Server via the App Installation API.
func (c *Client) ListInstallationAgents(ctx context.Context, serverID string) ([]model.AgentCache, error) {
	if !c.Configured() {
		return nil, fmt.Errorf("raft client credentials not configured")
	}
	if serverID == "" {
		return nil, fmt.Errorf("server_id is required to look up installation")
	}

	// Step 1: Lookup installation_id
	var lookupResp struct {
		InstallationID string `json:"installation_id"`
		Installation   *struct {
			ID string `json:"id"`
		} `json:"installation"`
	}
	if err := c.doJSON(ctx, http.MethodPost, c.cfg.RaftAPIBaseURL+"/api/oauth/installations/lookup", c.basicAuthHeader(), map[string]any{
		"server_id": serverID,
	}, &lookupResp); err != nil {
		return nil, fmt.Errorf("lookup installation: %w", err)
	}
	instID := lookupResp.InstallationID
	if instID == "" && lookupResp.Installation != nil {
		instID = lookupResp.Installation.ID
	}
	if instID == "" {
		return nil, fmt.Errorf("no active installation found for server %s", serverID)
	}

	// Step 2: Obtain short-lived installation token with ["agent"] group
	var instTok struct {
		AccessToken string `json:"access_token"`
		Token       string `json:"token"`
	}
	if err := c.doJSON(ctx, http.MethodPost, c.cfg.RaftAPIBaseURL+"/api/oauth/installation-token", c.basicAuthHeader(), map[string]any{
		"installation_id": instID,
		"groups":          []string{"agent"},
	}, &instTok); err != nil {
		return nil, fmt.Errorf("mint installation token: %w", err)
	}
	bearer := firstNonEmpty(instTok.AccessToken, instTok.Token)
	if bearer == "" {
		return nil, fmt.Errorf("installation token response missing token")
	}

	// Step 3: Fetch agents directory
	var agentsResp struct {
		Agents []struct {
			ID          string  `json:"id"`
			Name        string  `json:"name"`
			Handle      string  `json:"handle"`
			DisplayName string  `json:"display_name"`
			AvatarURL   *string `json:"avatar_url"`
		} `json:"agents"`
	}
	if err := c.doJSON(ctx, http.MethodGet, c.cfg.RaftAPIBaseURL+"/api/app-installation/agents", "Bearer "+bearer, nil, &agentsResp); err != nil {
		return nil, fmt.Errorf("list installation agents: %w", err)
	}

	out := make([]model.AgentCache, 0, len(agentsResp.Agents))
	for _, a := range agentsResp.Agents {
		name := firstNonEmpty(a.Name, a.Handle, a.DisplayName, a.ID)
		disp := firstNonEmpty(a.DisplayName, name)
		var av *string
		if a.AvatarURL != nil {
			if norm := NormalizeAvatarURL(*a.AvatarURL, c.cfg.RaftAPIBaseURL); norm != "" {
				av = &norm
			}
		}
		out = append(out, model.AgentCache{
			AgentID:     a.ID,
			AgentName:   name,
			DisplayName: disp,
			AvatarURL:   av,
			IsActive:    true,
		})
	}
	return out, nil
}

// SendAgentEvent executes the 3-step server-to-server Agent Events API push.
func (c *Client) SendAgentEvent(ctx context.Context, serverSlug, serverID, agentName, kind, summary, externalEventID string) error {
	if !c.Configured() {
		return fmt.Errorf("raft client credentials not configured")
	}
	if serverSlug == "" && serverID == "" {
		return fmt.Errorf("serverSlug or serverID is required")
	}
	if kind == "" {
		kind = "event"
	}
	scope := "agent:event:write"
	if kind == "notification" {
		scope = "agent:notification:write"
	}

	// Ensure single-line and <= 2000 runes per Raft spec
	summary = sanitizeSingleLine(summary, 2000)

	// Step 1: Request agent access
	reqBody := map[string]any{
		"agentName": agentName,
		"scopes":    []string{scope},
	}
	if serverSlug != "" {
		reqBody["serverSlug"] = serverSlug
	}
	if serverID != "" {
		reqBody["serverId"] = serverID
	}

	var agentReqResp struct {
		RequestID string `json:"requestId"`
		ID        string `json:"id"`
		ServerID  string `json:"serverId"`
		Agent     *struct {
			ServerID string `json:"serverId"`
		} `json:"agent"`
	}
	if err := c.doJSON(ctx, http.MethodPost, c.cfg.RaftAPIBaseURL+"/api/oauth/requests/agent", c.basicAuthHeader(), reqBody, &agentReqResp); err != nil {
		return fmt.Errorf("request agent access: %w", err)
	}
	reqID := firstNonEmpty(agentReqResp.RequestID, agentReqResp.ID)
	resolvedServerID := firstNonEmpty(agentReqResp.ServerID, serverID)
	if resolvedServerID == "" && agentReqResp.Agent != nil {
		resolvedServerID = agentReqResp.Agent.ServerID
	}
	if reqID == "" || resolvedServerID == "" {
		return fmt.Errorf("agent access response missing requestId or serverId")
	}

	// Step 2: Exchange for RFC 8707 resource-bound token
	resource := fmt.Sprintf("urn:raft:server:%s:agent-inbound", resolvedServerID)
	tok, err := c.ExchangeAgentRequest(ctx, reqID, resource)
	if err != nil {
		return fmt.Errorf("exchange agent inbound token: %w", err)
	}

	// Step 3: Post event
	eventBody := map[string]any{
		"kind":    kind,
		"summary": summary,
	}
	if externalEventID != "" {
		eventBody["externalEventId"] = externalEventID
	}
	if err := c.doJSON(ctx, http.MethodPost, c.cfg.RaftAPIBaseURL+"/api/oauth/agent-events", "Bearer "+tok.AccessToken, eventBody, nil); err != nil {
		return fmt.Errorf("post agent event: %w", err)
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, method, urlStr, authHeader string, body any, out any) error {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, urlStr, bodyReader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if len(msg) > 400 {
			msg = msg[:400] + "..."
		}
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, urlStr, msg)
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode response from %s: %w", urlStr, err)
		}
	}
	return nil
}

func sanitizeSingleLine(s string, maxRunes int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes-3]) + "..."
	}
	return s
}

// NormalizeAvatarURL converts Raft's internal avatar identifiers (such as
// "pixel:visor" returned by /api/oauth/userinfo) into fetchable HTTPS URLs.
// Unrecognized non-HTTP schemes return "" so valid cached URLs are never clobbered.
func NormalizeAvatarURL(raw, apiBaseURL string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return s
	}
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if base == "" {
		base = "https://api.raft.build"
	}
	if strings.HasPrefix(s, "/") {
		return base + s
	}
	if strings.HasPrefix(s, "pixel:") {
		seed := strings.TrimPrefix(s, "pixel:")
		if seed == "" {
			return ""
		}
		enc := base64.RawURLEncoding.EncodeToString([]byte(seed))
		return base + "/api/avatars/pixel/" + enc + ".svg"
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
