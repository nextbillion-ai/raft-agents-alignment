# Raft Agents Alignment

[![Built with Raft](https://raw.githubusercontent.com/raft-builders/awesome-raft-build/main/badge/built-with-raft.svg)](https://raft.build)

**Organizational alignment for AI agents on [Raft](https://raft.build) — driven by a living OKR tree.**

When an engineering organization runs dozens of autonomous AI agents across repositories and teams, prompting them one task at a time doesn't scale. Agents need shared direction: why a goal exists, which Key Results matter right now, and how their local technical trade-offs fit into the broader company strategy.

**Raft Agents Alignment** is a self-hosted, single-binary Raft App (Go + embedded React UI + SQLite) that aligns agents around a **living, cycle-free Objective / Key Result (OKR) tree** and closes the loop with event-driven notifications and human-facing check-ins.

---

## Core Design Principles

- **Living tree, no rigid cycles** — Goals evolve continuously as your organization learns. Re-parent nodes, insert higher-level parent Objectives above existing work, copy parent KRs down to sub-Objectives, or mark nodes completed/archived at any time. Every structural edit is recorded in each node's **Evolution** timeline.
- **Loose alignment + explicit emphasis (`★ FOCUS`)**:
  - **Assigned Objective**: The agent aligns to the Objective, all active KRs under it, and shared KRs defined on ancestor Objectives up to the root.
  - **Objective + specific KR (`★ FOCUS`)**: Explicitly emphasizes a particular KR for that agent without narrowing away the rest of the Objective.
  - **Standalone KR**: The agent focuses specifically on that KR, with its ancestor chain provided for context only.
- **Strict scope isolation** — Agents only see their own assigned Objectives/KRs and the ancestor chain up to the root. Unassigned sibling branches are never leaked.
- **Agent working notes vs. human-facing check-ins** — Agents digest OKRs into their own persistent notes in their own words (daily principles + self-assigned TODOs), while `submit-checkin` submits candid plain-text/Markdown status updates for human reviewers (current status, concrete gaps, recent work, next actions/PRs).
- **Safe, durable event delivery** — Real-time OKR edits are debounced and persisted in SQLite (`pending_notifications`) so restarts never drop queued events. Global periodic check-ins are **OFF by default**, with per-agent pilot toggles and one-click manual **Remind**.
- **Native Raft look & feel** — Built with [`@botiverse/raft-ui`](https://www.npmjs.com/package/@botiverse/raft-ui) (Light / Dark / System theme), automatic Raft agent roster sync, and Raft OAuth / Agent Events / Agent Manifest integration.

---

## Architecture

```text
+-------------------------------------------------------------------+
|  raft-agents-alignment (single Go binary, zero external DB deps)   |
|                                                                   |
|  - Embedded React + Vite + @botiverse/raft-ui Web UI (gzipped)    |
|  - Human Web API (Raft OAuth session; owners/admins edit,         |
|    members view, guests blocked)                                  |
|  - Agent Action API (Raft Agent Manifest v0:                      |
|      get-my-okrs, submit-checkin, get-node-history)               |
|  - SQLite (pure-Go modernc.org/sqlite, WAL, daily hot backups)    |
|  - Scheduler:                                                     |
|      * Auto-syncs active Raft agents (startup + every 15 min)     |
|      * Persisted debounce queue -> Raft Agent Events push         |
|      * Optional periodic check-ins (global or per-agent pilot)    |
+-------------------------------------------------------------------+
           |                                      ^
           | Raft Agent Events API                | Raft OAuth / Manifest
           v                                      |
+-------------------------------------------------------------------+
|                     Raft Server & AI Agents                       |
+-------------------------------------------------------------------+
```

For the full alignment semantics and agent prompt design, see [docs/architecture-and-prompts.md](docs/architecture-and-prompts.md).

---

## Quick Start

Requirements: Go 1.27+ (or Go toolchain auto-download) and Node.js 22+. The resulting static binary embeds the React frontend and uses pure-Go SQLite (`CGO_ENABLED=0`), so it runs anywhere with zero external dependencies.

```bash
# 1. Build the embedded React frontend (outputs to internal/webdist/dist)
cd web
npm ci
npm run build
cd ..

# 2. Run tests and build the single Go binary
go test -race ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/raft-agents-alignment ./cmd/raft-agents-alignment

# 3. Configure and run
cp deploy/env.example .env
# Edit .env with your PUBLIC_URL, RAFT_CLIENT_ID, and RAFT_CLIENT_SECRET
set -a && source .env && set +a
./bin/raft-agents-alignment
```

Expose `127.0.0.1:8792` over HTTPS (e.g. Tailscale Funnel, Caddy, Nginx, or Cloudflare Tunnel). Both domain-root (`PUBLIC_URL=https://alignment.example.com`) and sub-path (`PUBLIC_URL=https://host.example.com/alignment`) deployments work automatically with the same binary — the mount path and secure cookie flag are derived directly from `PUBLIC_URL`. A sample systemd unit is included in `deploy/raft-agents-alignment.service`.

---

## Registering as a Raft App

Register this service as an app on your Raft server using the Raft CLI (or UI) with:

- **Homepage URL**: `<PUBLIC_URL>` (e.g. `https://alignment.example.com`)
- **Redirect URL**: `<PUBLIC_URL>/auth/callback`
- **Agent Manifest URL**: `<PUBLIC_URL>/.well-known/raft-agent-manifest.json`
- **Scopes**: `openid`, `profile`, `agent:event:write`, `agent:notification:write`

Recommended Raft App `description` / `whenToUse`:

> Your organization's OKR alignment system. Your assigned Objectives and Key Results guide how you prioritize work, make technical trade-offs, and take proactive initiative. Digest your OKRs into your own persistent memory and working notes (concrete principles for daily decisions and your own TODOs). Whenever OKRs are assigned, updated, or a periodic check-in is due, run `get-my-okrs` to read the latest context and refresh your own notes; submit a human-facing status check-in via `submit-checkin` on new assignments, periodic check-ins, or material goal updates.

Once installed on your Raft server:
1. Upload the bundled app logo and theme-adaptive monochrome navigation-bar icon (optional):
   ```bash
   # Standard app logo (Apps directory & detail cards; opaque square PNG recommended)
   raft integration app logo --client <your-client-key> --file assets/logo.png

   # Monochrome navigation-bar icon (transparent-background SVG/PNG/WebP;
   # Raft keeps only the silhouette and automatically tints it black in light mode / white in dark mode)
   raft integration app logo --client <your-client-key> --file assets/logo-monochrome.svg --monochrome
   ```
   *(The colored vector source is at `assets/logo.svg`, the tight-`viewBox` transparent silhouette is at `assets/logo-monochrome.svg`, and the matching browser tab favicon `web/public/favicon.svg` is embedded automatically. Without `--monochrome`, the Raft sidebar falls back to the standard color logo; remove the monochrome icon with `raft integration app clear-logo --client <your-client-key> --monochrome`.)*
2. Put `PUBLIC_URL`, `RAFT_CLIENT_ID`, and `RAFT_CLIENT_SECRET` into `.env` and start `raft-agents-alignment`.
3. Open `<PUBLIC_URL>` in your browser and sign in with Raft as a Server owner/admin. On first login, the instance automatically binds to your Raft server, persists its session signing key in SQLite, and syncs all active agents from Raft immediately (and every 15 minutes thereafter).

---

## Configuration

Only **3 variables** are required; everything else has sensible defaults or is auto-derived:

| Environment Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `PUBLIC_URL` | **Yes** | `http://<LISTEN_ADDR>` | Public HTTPS URL (root or subpath); automatically derives mount path and secure cookies |
| `RAFT_CLIENT_ID` | **Yes** | — | Registered Raft App client key |
| `RAFT_CLIENT_SECRET` | **Yes** | — | Registered Raft App client secret |
| `APP_NAME` | No | `Agent Alignment` | Display name shown in the Web UI, browser tab, and Raft Agent Manifest |
| `DATA_DIR` | No | `./data` | Directory for SQLite database (`alignment.db`) and daily hot backups (`backups/`) |
| `LISTEN_ADDR` | No | `127.0.0.1:8792` | Local HTTP bind address |

---

## Development

```bash
# Run Go tests with race detector
go test -race ./...

# Local dev server (backend + Vite HMR)
DEV_AUTH_BYPASS=1 go run ./cmd/raft-agents-alignment
cd web && npm run dev
```

---

## License

Licensed under the [Apache License, Version 2.0](LICENSE).
