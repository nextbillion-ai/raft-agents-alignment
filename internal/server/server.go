package server

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/auth"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/dispatch"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/raftclient"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/webdist"
)

type Server struct {
	cfg       config.Config
	store     *store.SQLiteStore
	auth      *auth.Manager
	raft      raftclient.EventSender
	scheduler *dispatch.Scheduler
	handler   http.Handler
}

func New(
	cfg config.Config,
	st *store.SQLiteStore,
	authMgr *auth.Manager,
	raft raftclient.EventSender,
	sched *dispatch.Scheduler,
) (*Server, error) {
	s := &Server{
		cfg:       cfg,
		store:     st,
		auth:      authMgr,
		raft:      raft,
		scheduler: sched,
	}

	mux := http.NewServeMux()

	// Health & Manifest (public)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /.well-known/raft-agent-manifest.json", s.handleManifest)
	mux.HandleFunc("GET /.well-known/slock-agent-manifest.json", s.handleManifest)

	// OAuth / Session routes
	mux.HandleFunc("GET /auth/login", s.auth.HandleLogin)
	mux.HandleFunc("GET /login", s.auth.HandleLogin)
	mux.HandleFunc("GET /auth/callback", s.auth.HandleCallback)
	mux.HandleFunc("POST /auth/logout", s.auth.HandleLogout)
	mux.HandleFunc("GET /api/context", s.handleContextCheck)
	mux.HandleFunc("GET /api/me", s.handleMe)

	// Human Web UI APIs
	mux.HandleFunc("GET /api/dashboard", s.handleDashboard)
	mux.HandleFunc("GET /api/tree", s.handleGetTree)
	mux.HandleFunc("POST /api/nodes", s.handleCreateNode)
	mux.HandleFunc("PATCH /api/nodes/{id}", s.handleUpdateNode)
	mux.HandleFunc("DELETE /api/nodes/{id}", s.handleDeleteNode)
	mux.HandleFunc("POST /api/nodes/{id}/insert-parent", s.handleInsertParent)
	mux.HandleFunc("POST /api/nodes/{id}/copy-parent-krs", s.handleCopyParentKRs)
	mux.HandleFunc("GET /api/nodes/{id}/checkins", s.handleNodeCheckins)
	mux.HandleFunc("GET /api/nodes/{id}/events", s.handleNodeEvents)
	mux.HandleFunc("GET /api/agents", s.handleListAgents)
	mux.HandleFunc("POST /api/agents/sync", s.handleSyncAgents)
	mux.HandleFunc("PATCH /api/agents/{id}/daily-drive", s.handleToggleAgentDailyDrive)
	mux.HandleFunc("POST /api/agents/{id}/nudge", s.handleNudgeAgent)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PATCH /api/settings", s.handleUpdateSettings)
	mux.HandleFunc("GET /api/dispatch-logs", s.handleListDispatchLogs)
	mux.HandleFunc("GET /api/pending-notifications", s.handlePendingNotifications)
	mux.HandleFunc("POST /api/pending-notifications/flush", s.handleFlushNotifications)
	mux.HandleFunc("GET /api/backup/export", s.handleExportBackup)

	// Agent Manifest Action APIs (strictly own-tree scoped; no global tree endpoint)
	mux.HandleFunc("GET /api/agent/my-okrs", s.handleAgentMyOKRs)
	mux.HandleFunc("POST /api/agent/checkins", s.handleAgentSubmitCheckin)
	mux.HandleFunc("GET /api/agent/nodes/{node_id}/checkins", s.handleAgentNodeHistory)

	// Embedded React SPA fallback
	distFS, err := webdist.FS()
	if err != nil {
		return nil, err
	}
	mux.Handle("/", s.spaHandler(distFS))

	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" && r.URL.Path != cfg.BasePath+"/healthz" {
			log.Printf("http %s %s", r.Method, r.URL.Path)
		}
		if cfg.BasePath != "" && strings.HasPrefix(r.URL.Path, cfg.BasePath) {
			trimmed := strings.TrimPrefix(r.URL.Path, cfg.BasePath)
			if trimmed == "" {
				trimmed = "/"
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = trimmed
			mux.ServeHTTP(w, r2)
			return
		}
		mux.ServeHTTP(w, r)
	})

	s.handler = withGzip(s.auth.WithPrincipal(wrapped))
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) spaHandler(distFS fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(distFS))
	appName := s.cfg.AppName
	if appName == "" {
		appName = "Agent Alignment"
	}
	baseHref := s.cfg.BasePath + "/"
	appCfgJSON, _ := json.Marshal(map[string]string{
		"basePath": s.cfg.BasePath,
		"appName":  appName,
	})
	headInject := fmt.Sprintf(
		`<base href="%s" /><script>window.__APP_CONFIG__=%s;</script>`,
		html.EscapeString(baseHref),
		string(appCfgJSON),
	)

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		indexBytes, err := fs.ReadFile(distFS, "index.html")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		htmlStr := string(indexBytes)
		if idx := strings.Index(htmlStr, "<head>"); idx >= 0 {
			htmlStr = htmlStr[:idx+len("<head>")] + "\n    " + headInject + htmlStr[idx+len("<head>"):]
		}
		if start := strings.Index(htmlStr, "<title>"); start >= 0 {
			if end := strings.Index(htmlStr[start:], "</title>"); end >= 0 {
				htmlStr = htmlStr[:start] + "<title>" + html.EscapeString(appName) + "</title>" + htmlStr[start+end+len("</title>"):]
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, htmlStr)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/.well-known/") {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found")
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." || clean == "index.html" {
			serveIndex(w, r)
			return
		}
		if f, err := distFS.Open(clean); err == nil {
			_ = f.Close()
			if strings.HasPrefix(clean, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			fileServer.ServeHTTP(w, r)
			return
		}
		serveIndex(w, r)
	})
}

var gzipPool = sync.Pool{
	New: func() any {
		gz, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return gz
	},
}

func shouldSkipGzipPath(p string) bool {
	lower := strings.ToLower(p)
	for _, ext := range []string{".webp", ".png", ".jpg", ".jpeg", ".gif", ".ico", ".woff", ".woff2", ".zip", ".gz", ".br", ".db"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return strings.HasSuffix(lower, "/api/backup/export")
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	wroteHeader bool
	bypass      bool
}

func (g *gzipResponseWriter) WriteHeader(statusCode int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true

	ct := strings.ToLower(g.Header().Get("Content-Type"))
	if statusCode == http.StatusNoContent ||
		(statusCode >= 300 && statusCode < 400) ||
		strings.HasPrefix(ct, "image/webp") ||
		strings.HasPrefix(ct, "image/png") ||
		strings.HasPrefix(ct, "image/jpeg") ||
		strings.HasPrefix(ct, "image/gif") ||
		strings.HasPrefix(ct, "application/octet-stream") {
		g.bypass = true
		g.ResponseWriter.WriteHeader(statusCode)
		return
	}

	g.Header().Del("Content-Length")
	g.Header().Del("Accept-Ranges")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.ResponseWriter.WriteHeader(statusCode)
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	if !g.wroteHeader {
		if g.Header().Get("Content-Type") == "" {
			g.Header().Set("Content-Type", http.DetectContentType(b))
		}
		g.WriteHeader(http.StatusOK)
	}
	if g.bypass {
		return g.ResponseWriter.Write(b)
	}
	if g.gz == nil {
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
	}
	return g.gz.Write(b)
}

func (g *gzipResponseWriter) Close() {
	if g.wroteHeader && !g.bypass && g.gz == nil {
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(g.ResponseWriter)
		g.gz = gz
	}
	if g.gz != nil {
		_ = g.gz.Close()
		gzipPool.Put(g.gz)
		g.gz = nil
	}
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			!strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") ||
			shouldSkipGzipPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		gzw := &gzipResponseWriter{ResponseWriter: w}
		defer gzw.Close()
		next.ServeHTTP(gzw, r)
	})
}

func (s *Server) requirePrincipal(w http.ResponseWriter, r *http.Request) (model.Principal, bool) {
	p, ok := auth.PrincipalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Please sign in with Raft.")
		return model.Principal{}, false
	}
	if p.ServerRole == "guest" {
		writeError(w, http.StatusForbidden, "FORBIDDEN", "Guest accounts are not allowed.")
		return model.Principal{}, false
	}
	return p, true
}

func (s *Server) requireHuman(w http.ResponseWriter, r *http.Request) (model.Principal, bool) {
	p, ok := s.requirePrincipal(w, r)
	if !ok {
		return model.Principal{}, false
	}
	if p.PrincipalType != "human" {
		writeError(w, http.StatusForbidden, "HUMAN_REQUIRED", "This endpoint is for human Web UI users.")
		return model.Principal{}, false
	}
	return p, true
}

func (s *Server) requireEditor(w http.ResponseWriter, r *http.Request) (model.Principal, bool) {
	p, ok := s.requireHuman(w, r)
	if !ok {
		return model.Principal{}, false
	}
	if !p.CanEditOKR() {
		writeError(w, http.StatusForbidden, "ADMIN_REQUIRED", "Only Server owners and admins can edit OKRs or settings.")
		return model.Principal{}, false
	}
	return p, true
}

func (s *Server) requireAgent(w http.ResponseWriter, r *http.Request) (model.Principal, bool) {
	p, ok := s.requirePrincipal(w, r)
	if !ok {
		return model.Principal{}, false
	}
	if p.PrincipalType != "agent" {
		writeError(w, http.StatusForbidden, "AGENT_REQUIRED", "This action is for Raft Agents.")
		return model.Principal{}, false
	}
	return p, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": msg,
		"code":  code,
	})
}
