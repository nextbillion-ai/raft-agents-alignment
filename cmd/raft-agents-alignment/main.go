package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/auth"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/config"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/dispatch"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/raftclient"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/server"
	"github.com/nextbillion-ai/raft-agents-alignment/internal/store"
)

func main() {
	cfg := config.Load()

	st, err := store.OpenSQLite(cfg.DBPath)
	if err != nil {
		log.Fatalf("failed to open sqlite db at %s: %v", cfg.DBPath, err)
	}
	defer st.Close()

	if cfg.SessionSecret == "" {
		secret, err := st.EnsureSessionSecret(context.Background())
		if err != nil {
			log.Fatalf("failed to initialize session secret: %v", err)
		}
		cfg.SessionSecret = secret
	}

	raft := raftclient.New(cfg)
	authMgr := auth.NewManager(cfg, raft, st)
	sched := dispatch.NewScheduler(cfg, st, raft)

	srv, err := server.New(cfg, st, authMgr, raft, sched)
	if err != nil {
		log.Fatalf("failed to initialize http server: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	authMgr.SetOnServerBound(func() {
		sched.TriggerAgentSync(ctx)
	})

	go sched.Start(ctx)

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("%s listening on %s (public=%s, db=%s, daily_drive=default_off)", cfg.AppName, cfg.ListenAddr, cfg.PublicBaseURL, cfg.DBPath)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Printf("shutting down %s...", cfg.AppName)
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = httpServer.Shutdown(shutdownCtx)
}
