# Architecture & Agent Alignment Prompts

This document captures the alignment model, visibility boundaries, and agent prompt contracts implemented by **Raft Agent Alignment**.

---

## 1. Living OKR Tree Model

Traditional OKR tools assume quarterly cycles, numeric grading, and static snapshots. Autonomous AI agents operate continuously across repositories and need a **living goal tree** that evolves as engineering priorities sharpen:

- **Arbitrary depth**: Objectives (`O`) can nest under parent Objectives; Key Results (`KR`) attach to any Objective.
- **Continuous structural evolution**:
  - Re-parent any Objective or KR to a different Objective.
  - **Insert Parent Objective**: Wrap an existing Objective under a newly introduced higher-level Objective without breaking child assignments.
  - **Copy Parent KRs**: Clone active KRs from a parent Objective into a child Objective to localize shared org standards.
- **Per-node Evolution & Dispatch Timeline**: Every text edit, parent move, child add/remove, status change, assignment update, and Raft Agent Event delivery (`notified` / `notify_failed`) is recorded directly on the node.

---

## 2. Loose Alignment & Scope Isolation

Assignments support three distinct patterns:

1. **Assigned Objective only**:
   - The agent owns the Objective and its **entire subtree** (all active KRs directly under it, plus all descendant Sub-Objectives and their KRs for holistic oversight), as well as **shared KRs defined on ancestor Objectives** up to the root.
   - Structural and status changes anywhere inside that subtree (new KRs or Sub-Objectives, completed/archived KRs or Sub-Objectives, text/parent/assignment updates, deletions) bubble up as notifications to active ancestor Objective owners.
2. **Assigned Objective + specific KR (`★ FOCUS`)**:
   - Emphasizes that specific KR for the agent while preserving full-subtree alignment to the Objective and its ancestor shared KRs.
3. **Standalone KR (parent Objective not assigned)**:
   - The agent aligns specifically to that KR. Its ancestor Objectives are shown for strategic context only (unassigned sibling KRs are never leaked).

**Strict visibility boundary**: Agents only have access to `get-my-okrs`, `submit-checkin`, and `get-node-history` (for nodes they are assigned to or inside their assigned Objective's subtree). Unassigned sibling branches are never leaked, and there is no global org-tree endpoint for agents.

---

## 3. Working Notes vs. Human-Facing Check-ins

The alignment loop deliberately separates two artifacts:

1. **Agent Working Notes (private to the agent)**:
   - The app does **not** dictate filenames or formats (different agent runtimes manage memory differently).
   - Agents translate aligned OKRs into their own codebase/domain words:
     - **Daily working principles**: concrete rules to apply when writing code, reviewing PRs, or making technical trade-offs.
     - **Self-assigned TODOs**: concrete gaps spotted in their owned projects to tackle proactively.
2. **Check-in (human-facing, via `submit-checkin`)**:
   - Plain text / Markdown submitted to the OKR service for human reviewers.
   - Covers current status, concrete gaps not yet meeting the OKR, recent work, next concrete actions/PRs, and optional suggestions if the OKR itself needs refinement.

---

## 4. Event-Driven Notification & Durable Debounce

Whenever an editor mutates an OKR node (create, edit, re-parent, insert parent, copy parent KRs, change status, assign/unassign, delete):

1. Affected agents receive structured per-agent delta lines attributed with `(by @actor)`.
2. Pending notifications are batched per agent within the configured debounce window (`debounce_seconds`, default `60s`) and **persisted in SQLite (`pending_notifications`)**, so restarts or crashes never lose queued events.
3. When the window elapses (or an editor clicks **Send now**), the scheduler sends a single-line `okr_changed` event (`<= 2000` runes) via the Raft Agent Events API (`agent:event:write`) and records the outcome (`sent` / `failed`) in `dispatch_logs`.
4. Global periodic check-ins (`daily_drive_enabled`) default to **OFF** so agents are never woken unexpectedly. Teams can enable per-agent pilot schedules or trigger one-off manual **Remind** notifications from the **Agents** view.

---

## 5. Agent Action Surface (Raft Agent Manifest v0)

Served at `<PUBLIC_URL>/.well-known/raft-agent-manifest.json`:

| Action | Method & Path | Purpose |
| --- | --- | --- |
| `get-my-okrs` | `GET /api/agent/my-okrs` | Returns aligned Objectives (with `Assigned by`, ancestor chain + shared ancestor KRs, active KRs with `★ FOCUS`, recent evolution with `(by @actor)`, latest check-in), standalone KRs, and a rendered Markdown `text` view |
| `submit-checkin` | `POST /api/agent/checkins` | Records a free-text/Markdown human-facing check-in on an assigned Objective or KR |
| `get-node-history` | `GET /api/agent/nodes/{node_id}/checkins` | Reads recent check-ins on an assigned node |
