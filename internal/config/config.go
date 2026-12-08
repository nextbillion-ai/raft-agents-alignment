package config

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	DefaultRaftAPIBaseURL = "https://api.raft.build"
	DefaultRaftAppBaseURL = "https://app.raft.build"
)

type Config struct {
	AppName          string
	ListenAddr       string
	DataDir          string
	BasePath         string // derived automatically from PublicBaseURL path ("" or "/okr")
	PublicBaseURL    string // e.g. "https://alignment.example.com" or "https://host.ts.net/okr"
	DBPath           string // <DataDir>/alignment.db
	BackupDir        string // <DataDir>/backups
	RaftAPIBaseURL   string // default "https://api.raft.build"
	RaftAppBaseURL   string // default "https://app.raft.build"
	RaftClientID     string
	RaftClientSecret string
	SessionSecret    string // auto-generated & persisted in SQLite if empty
	CookieSecure     bool   // derived automatically from PublicBaseURL scheme
	DevAuthBypass    bool   // ONLY for local dev / automated tests when explicitly enabled
}

func Load() Config {
	appName := getEnv("APP_NAME", "Agent Alignment")
	listenAddr := getEnv("LISTEN_ADDR", "127.0.0.1:8792")
	dataDir := getEnv("DATA_DIR", "./data")

	defaultPublic := "http://" + listenAddr
	if strings.HasPrefix(listenAddr, ":") {
		defaultPublic = "http://localhost" + listenAddr
	}
	publicBase := strings.TrimRight(getEnv("PUBLIC_URL", defaultPublic), "/")
	basePath := extractBasePath(publicBase)

	return Config{
		AppName:          appName,
		ListenAddr:       listenAddr,
		DataDir:          dataDir,
		BasePath:         basePath,
		PublicBaseURL:    publicBase,
		DBPath:           filepath.Join(dataDir, "alignment.db"),
		BackupDir:        filepath.Join(dataDir, "backups"),
		RaftAPIBaseURL:   DefaultRaftAPIBaseURL,
		RaftAppBaseURL:   DefaultRaftAppBaseURL,
		RaftClientID:     strings.TrimSpace(os.Getenv("RAFT_CLIENT_ID")),
		RaftClientSecret: strings.TrimSpace(os.Getenv("RAFT_CLIENT_SECRET")),
		CookieSecure:     strings.HasPrefix(publicBase, "https://"),
		DevAuthBypass:    os.Getenv("DEV_AUTH_BYPASS") == "1",
	}
}

func extractBasePath(publicURL string) string {
	u, err := url.Parse(publicURL)
	if err != nil {
		return ""
	}
	p := strings.TrimRight(strings.TrimSpace(u.Path), "/")
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func (c Config) RedirectURL() string {
	return c.PublicBaseURL + "/auth/callback"
}

func (c Config) ManifestURL() string {
	return c.PublicBaseURL + "/.well-known/raft-agent-manifest.json"
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
