package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/raftclient"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
)

const (
	SessionCookieName = "okr_session"
	StateCookieName   = "okr_oauth_state"
)

type ctxKey string

const principalCtxKey ctxKey = "principal"

type sessionPayload struct {
	Principal model.Principal `json:"principal"`
	ExpiresAt int64           `json:"exp"`
}

type oauthStatePayload struct {
	State        string `json:"state"`
	CodeVerifier string `json:"code_verifier"`
	ExpiresAt    int64  `json:"exp"`
}

type Manager struct {
	cfg           config.Config
	raft          *raftclient.Client
	store         *store.SQLiteStore
	onServerBound func()
}

func NewManager(cfg config.Config, raft *raftclient.Client, st *store.SQLiteStore) *Manager {
	return &Manager{cfg: cfg, raft: raft, store: st}
}

// SetOnServerBound registers an optional callback invoked when the instance
// first discovers and binds its Raft server metadata during OAuth login.
func (m *Manager) SetOnServerBound(fn func()) {
	m.onServerBound = fn
}

func (m *Manager) cookiePath() string {
	if m.cfg.BasePath == "" {
		return "/"
	}
	return m.cfg.BasePath
}

func (m *Manager) signJSON(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(m.cfg.SessionSecret))
	mac.Write([]byte(enc))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return enc + "." + sig, nil
}

func (m *Manager) verifyJSON(token string, out any) error {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return errors.New("malformed token")
	}
	mac := hmac.New(sha256.New, []byte(m.cfg.SessionSecret))
	mac.Write([]byte(parts[0]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
		return errors.New("invalid signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (m *Manager) SetSessionCookie(w http.ResponseWriter, p model.Principal) error {
	ttl := 24 * time.Hour
	if p.PrincipalType == "agent" {
		ttl = 12 * time.Hour
	}
	val, err := m.signJSON(sessionPayload{
		Principal: p,
		ExpiresAt: time.Now().Add(ttl).Unix(),
	})
	if err != nil {
		return err
	}
	sameSite := http.SameSiteLaxMode
	if m.cfg.CookieSecure {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    val,
		Path:     m.cookiePath(),
		HttpOnly: true,
		Secure:   m.cfg.CookieSecure,
		SameSite: sameSite,
		MaxAge:   int(ttl.Seconds()),
	})
	return nil
}

func (m *Manager) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     m.cookiePath(),
		HttpOnly: true,
		Secure:   m.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (m *Manager) ReadPrincipal(r *http.Request) (*model.Principal, error) {
	if m.cfg.DevAuthBypass {
		if hdr := r.Header.Get("X-Dev-Principal"); hdr != "" {
			var p model.Principal
			if err := json.Unmarshal([]byte(hdr), &p); err == nil && p.UserID != "" {
				return &p, nil
			}
		}
	}

	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return nil, errors.New("unauthenticated")
	}
	var sp sessionPayload
	if err := m.verifyJSON(c.Value, &sp); err != nil {
		return nil, err
	}
	if time.Now().Unix() > sp.ExpiresAt {
		return nil, errors.New("session expired")
	}
	return &sp.Principal, nil
}

func PrincipalFromContext(ctx context.Context) (model.Principal, bool) {
	p, ok := ctx.Value(principalCtxKey).(model.Principal)
	return p, ok
}

func (m *Manager) WithPrincipal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, err := m.ReadPrincipal(r); err == nil && p != nil {
			r = r.WithContext(context.WithValue(r.Context(), principalCtxKey, *p))
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Manager) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if !m.raft.Configured() {
		writeAuthError(w, http.StatusServiceUnavailable, "OAUTH_NOT_CONFIGURED", "RAFT_CLIENT_ID and RAFT_CLIENT_SECRET are not configured yet.")
		return
	}
	state := randomURLToken(24)
	verifier := randomURLToken(32)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	stateCookie, err := m.signJSON(oauthStatePayload{
		State:        state,
		CodeVerifier: verifier,
		ExpiresAt:    time.Now().Add(10 * time.Minute).Unix(),
	})
	if err != nil {
		writeAuthError(w, http.StatusInternalServerError, "STATE_ERROR", "Failed to create OAuth state.")
		return
	}
	sameSite := http.SameSiteLaxMode
	if m.cfg.CookieSecure {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(w, &http.Cookie{
		Name:     StateCookieName,
		Value:    stateCookie,
		Path:     m.cookiePath(),
		HttpOnly: true,
		Secure:   m.cfg.CookieSecure,
		SameSite: sameSite,
		MaxAge:   600,
	})

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", m.cfg.RaftClientID)
	q.Set("redirect_uri", m.cfg.RedirectURL())
	q.Set("scope", "openid profile")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")

	authURL := m.cfg.RaftAPIBaseURL + "/api/oauth/authorize?" + q.Encode()
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (m *Manager) HandleCallback(w http.ResponseWriter, r *http.Request) {
	if !m.raft.Configured() {
		writeAuthError(w, http.StatusServiceUnavailable, "OAUTH_NOT_CONFIGURED", "Raft OAuth credentials are not configured.")
		return
	}
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		writeAuthError(w, http.StatusBadRequest, "OAUTH_ERROR", errParam+": "+r.URL.Query().Get("error_description"))
		return
	}

	code := strings.TrimSpace(r.URL.Query().Get("code"))
	accessReq := strings.TrimSpace(r.URL.Query().Get("oauth_access_request"))
	stateParam := strings.TrimSpace(r.URL.Query().Get("state"))

	var tok *raftclient.TokenResponse
	var err error
	isBrowserFlow := false

	if accessReq != "" {
		// Stateless Agent CLI handoff using oauth_access_request
		tok, err = m.raft.ExchangeAgentRequest(r.Context(), accessReq, "")
	} else if code != "" {
		// Check if this is a browser flow with a state cookie + PKCE verifier
		var verifier string
		if stateParam != "" {
			if sc, cerr := r.Cookie(StateCookieName); cerr == nil && sc.Value != "" {
				var sp oauthStatePayload
				if verr := m.verifyJSON(sc.Value, &sp); verr == nil && time.Now().Unix() <= sp.ExpiresAt && sp.State == stateParam {
					verifier = sp.CodeVerifier
					isBrowserFlow = true
				} else {
					writeAuthError(w, http.StatusBadRequest, "INVALID_STATE", "OAuth state mismatch or expired. Please start login again.")
					return
				}
			}
		}
		// Clear one-time state cookie if present
		http.SetCookie(w, &http.Cookie{
			Name:     StateCookieName,
			Value:    "",
			Path:     m.cookiePath(),
			HttpOnly: true,
			Secure:   m.cfg.CookieSecure,
			MaxAge:   -1,
		})
		// IMPORTANT: For Agent CLI handoff without PKCE, verifier is "" and omitted from token request.
		tok, err = m.raft.ExchangeAuthCode(r.Context(), code, m.cfg.RedirectURL(), verifier)
	} else {
		writeAuthError(w, http.StatusBadRequest, "MISSING_CODE", "Missing code or oauth_access_request parameter.")
		return
	}

	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "TOKEN_EXCHANGE_FAILED", err.Error())
		return
	}

	principal, err := m.raft.GetUserInfo(r.Context(), tok.AccessToken)
	if err != nil {
		writeAuthError(w, http.StatusUnauthorized, "USERINFO_FAILED", err.Error())
		return
	}

	if principal.ServerRole == "guest" {
		writeAuthError(w, http.StatusForbidden, "GUEST_FORBIDDEN", "Guest accounts cannot access this application.")
		return
	}

	// Capture server metadata from Raft serverinfo and enforce single-server tenant boundary.
	srvInfo, serr := m.raft.GetServerInfo(r.Context(), tok.AccessToken)
	resolvedServerID := principal.ServerID
	resolvedServerSlug := principal.ServerSlug
	resolvedServerName := ""
	if serr == nil && srvInfo != nil {
		if srvInfo.ID != "" {
			resolvedServerID = srvInfo.ID
			principal.ServerID = srvInfo.ID
		}
		if srvInfo.Slug != "" {
			resolvedServerSlug = srvInfo.Slug
			principal.ServerSlug = srvInfo.Slug
		}
		resolvedServerName = srvInfo.Name
	}

	existingSettings, _ := m.store.GetSettings(r.Context())
	if existingSettings.ServerID != "" && resolvedServerID != "" && resolvedServerID != existingSettings.ServerID {
		writeAuthError(w, http.StatusForbidden, "WRONG_SERVER", "This instance is already bound to a different Raft Server.")
		return
	}
	if resolvedServerID != "" || resolvedServerSlug != "" {
		wasUnbound := existingSettings.ServerID == "" && resolvedServerID != ""
		_ = m.store.SaveServerMeta(r.Context(), resolvedServerID, resolvedServerSlug, resolvedServerName)
		if wasUnbound && m.onServerBound != nil {
			go m.onServerBound()
		}
	}

	if principal.PrincipalType == "agent" {
		_ = m.store.EnsureAgentInCache(r.Context(), principal.UserID, principal.Name, principal.DisplayName, principal.AvatarURL)
	}

	if err := m.SetSessionCookie(w, *principal); err != nil {
		writeAuthError(w, http.StatusInternalServerError, "SESSION_ERROR", "Failed to issue session cookie.")
		return
	}

	if !isBrowserFlow && principal.PrincipalType == "agent" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":    "authenticated",
			"principal": principal,
		})
		return
	}

	target := m.cfg.BasePath
	if target == "" {
		target = "/"
	} else {
		target += "/"
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	m.ClearSessionCookie(w)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "logged_out"})
}

func randomURLToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func writeAuthError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": msg,
		"code":  code,
	})
}
