# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Claude Controller — a system for remotely controlling multiple Claude Code sessions from any device. Two modes: **hook mode** (Claude Code runs independently, hooks relay prompts/responses) and **managed mode** (server spawns `claude -p` directly, streaming output to a web UI). Components: Go server with embedded web UI, Claude Code hooks (bash + PowerShell), and a native SwiftUI iOS app. No cloud services — everything runs locally with ngrok tunneling.

## Build & Test Commands

### Go Server
```bash
cd server && go build -o claude-controller .   # Build
cd server && go test ./... -v                  # Run all tests
cd server && go test ./db/ -v                  # Test DB layer only
cd server && go test ./api/ -v                 # Test API handlers only
cd server && go test ./api/ -v -run TestName   # Run single test
cd server && go run .                          # Run server (starts on :8080)
cd server && go run . --port 9090              # Custom port
```

### iOS App
Open `ios/ClaudeController/` in Xcode. Build target: iOS 17.0+.

### Docker
```bash
docker compose up --build                       # Build and run in container
NGROK_AUTHTOKEN=xxx docker compose up --build   # With ngrok tunnel
docker compose down                             # Stop
```

### Hooks
```bash
./hooks/install.sh                             # Install hooks into Claude Code settings
```

## Git Workflow

Always create a feature branch before starting work — never commit directly to `main`.

```bash
git checkout -b feat/<short-description>   # Start work on a new branch
# ... make changes, commit ...
git push -u origin feat/<short-description>
gh pr create                               # Open a PR when ready
```

## Architecture

- `server/` — Go REST API. `db/` = SQLite layer, `api/` = HTTP handlers + middleware, `tunnel/` = ngrok management, `managed/` = managed session process lifecycle + NDJSON streaming, `web/` = embedded Alpine.js web UI.
- `hooks/` — Bash (macOS) and PowerShell (Windows) scripts triggered by Claude Code Stop and Notification events. Stop hook blocks and long-polls the local server for the user's response. Hooks skip execution when `CLAUDE_CONTROLLER_MANAGED=1` (set by managed sessions to prevent duplicate registrations).
- `ios/` — SwiftUI app. `Services/` has API client and adaptive polling, `Views/` has all screens, `Models/` has Codable types matching server JSON.

## Key Design Decisions

### Hook Mode
- Stop hook returns `{"decision": "block", "reason": "..."}` JSON to feed responses back to Claude as context
- `stop_hook_active` field in hook input prevents infinite loops — when true, only check for queued instructions
- Instructions from the web UI/iOS app queue and deliver on the next Stop event (cannot interrupt Claude mid-turn)
- Long-poll: server holds HTTP connection up to 30s, hook retries indefinitely until user responds

### Managed Mode
- Two backends selected via `MANAGED_MODE` env: `interactive` (default) and `print` (legacy rollback path; forced on Windows)
- **Interactive backend** (`server/managed/interactive.go`): one long-lived interactive `claude` process per session under a PTY (`creack/pty`), so usage bills against the Claude Code subscription instead of the API. Prompts injected via bracketed paste; interrupts via ESC keystroke. Structured output comes from tailing the native transcript JSONL in `~/.claude/projects/` (`transcript.go`), forwarded raw to the existing SSE pipeline (shapes match stream-json). Turn lifecycle driven by per-session SessionStart/Stop/Notification hooks injected via a generated `--settings` file (`settings.go`); the hook command is the `claude-controller hook-signal` subcommand, which POSTs to `/api/sessions/{id}/hook-event`
- Interactive feature parity:
  - Tools: `--allowedTools` → `permissions.allow` in the generated settings file.
  - Turn limits: the server counts model rounds (unique assistant message IDs) per prompt, persists that count as `turn_count` (what the UI shows as Turns N/max, reset on every prompt and continuation), and sends ESC once the limit is hit — deferred for the whole limit round (its entries share a message ID; `stop_reason: tool_use` on a text block means tools follow) until every tool returns its tool_result, or the next round starts, so a mid-run Bash call is never rejected. A Stop button / workflow cancel cancels a held or sent turn-limit ESC so it never auto-continues; if that ESC fails to reach the PTY, the held limit is restored. The state machine and its transition table live in `server/api/turn_limit.go`.
  - CLI-internal turns: a turn the CLI starts on its own (task notification) gets its own count (late lines of a finished turn within `internalTurnGrace` never start one) and is auto-continued after a turn-limit stop, sharing one `max_continuations` budget across internal-turn chains until a real prompt.
  - Teardown: kill/clear/resume/delete go through `teardownSession`, which marks the current turn torn down first (restored if the teardown fails), and a continuation never resends once the interrupted process is gone, so a stopped session is never respawned by a pending auto-continue.
  - Budget caps: the server sums per-turn cost from transcript usage (`SessionCostTotal`).
  - Permissions: prompts bridge remotely via the `PermissionRequest` hook: the generated settings file wires `hook-signal --event permission_request`, which forwards the pending tool call to `/api/sessions/{id}/permission-request` (long-poll), the web UI shows an Allow/Deny card, and the decision returns as hook JSON (`decision.behavior`); on any relay error the hook emits nothing so the TUI dialog takes over (fail-open).
  - AskUserQuestion: detected in real time via a PreToolUse hook (matcher `AskUserQuestion` → `hook-signal --event question`), not the transcript — the CLI buffers the assistant entry containing a pending question and only flushes it to the transcript JSONL after the question is resolved, so transcript tailing can never surface a live question. The transcript path remains as a deduped fallback (`PendingQuestionManager` tracks pending/resolved tool_use_ids), and a tool_result matching the pending question clears the card (covers questions answered directly in the TUI). Web answers (`/question-respond`) must carry the pending `tool_use_id` (409 otherwise); answer count, option ranges and multi-select handling come from the stored question (400 on mismatch). Delivery is serialized per session and re-checks before every keystroke, stopping if the question was resolved elsewhere or a permission request is pending. Keys are relative, so once any key reached the TUI a failed delivery is never replayed: the question stays claimed and the handler returns 409 with `X-Question-Partial-Delivery: 1` (also on later attempts), and the web card locks with a "finish in the terminal" note; only a failure before the first key releases the claim for a retry. When the card's question no longer exists (answered in the TUI, superseded, or resolved mid-sequence) the 409 carries `X-Question-Resolved: 1` instead, and the card stays answered. Multi-select keys: Space toggles each option, Down past the "Other" row focuses Next/Submit, Enter advances; a review screen follows unless the dialog is one single-select question.
  - Known gap: images are referenced by file path in the prompt instead of inline.
- **Print backend** (legacy): each message uses a warm `claude -p --input-format stream-json` process; `--resume <uuid>` handles context continuity between turns; tool restrictions via `--allowedTools`, turn limits via `--max-turns`, budget caps via `--max-budget-usd`
- Sessions have a `mode` field (`"hook"` or `"managed"`) — both coexist in the same database
- NDJSON/transcript streaming → SSE to browser; messages persisted to `messages` table
- `/resume` command reads Claude Code's native `sessions-index.json` to let users continue previous CLI sessions in the web UI
- `claude_session_id` field decouples the managed session's stable ID from the CLI session being resumed
- `activity_state` field tracks session lifecycle: `working` (process running), `waiting` (process exited cleanly, awaiting input), `idle` (no process, error, or new session). Updated server-side at process start/exit. Frontend shows yellow pulsing dot (working), green dot (waiting), gray dot (idle). On server startup, stale `working` states are reset to `idle`.

### Shared
- SQLite with WAL mode + busy_timeout for concurrent writes from multiple hook scripts
- QR code pairing: Go server displays QR in terminal containing `{"url": "...", "key": "...", "version": 1}`
- Hooks talk to localhost only; ngrok tunnel is for remote access (web UI + iOS app)

## Spec & Plan

- Core design spec: `docs/superpowers/specs/2026-03-17-claude-controller-design.md`
- Core implementation plan: `docs/superpowers/plans/2026-03-17-claude-controller.md`
- Web UI spec: `docs/superpowers/specs/2026-03-18-web-ui-design.md`
- Web UI plan: `docs/superpowers/plans/2026-03-18-web-ui.md`
- Chat UI spec: `docs/superpowers/specs/2026-03-18-chat-ui-design.md`
- Chat UI plan: `docs/superpowers/plans/2026-03-18-chat-ui.md`
- Managed sessions spec: `docs/superpowers/specs/2026-03-19-managed-sessions-design.md`
- Managed sessions plan: `docs/superpowers/plans/2026-03-19-managed-sessions.md`
- Resume command spec: `docs/superpowers/specs/2026-03-19-resume-command-design.md`
- Resume command plan: `docs/superpowers/plans/2026-03-19-resume-command.md`
- SSE interrupt / auto-continue spec: `docs/superpowers/specs/2026-03-23-sse-interrupt-turns-management-design.md`
- SSE interrupt / auto-continue plan: `docs/superpowers/plans/2026-03-23-sse-interrupt-turns-management.md`
- Session activity state spec: `docs/superpowers/specs/2026-03-23-session-activity-state-design.md`
- Session activity state plan: `docs/superpowers/plans/2026-03-23-session-activity-state.md`
- Shortcut creator spec: `docs/superpowers/specs/2026-04-03-shortcut-creator-design.md`
- Shortcut creator plan: `docs/superpowers/plans/2026-04-03-shortcut-creator.md`
- Status line spec: `docs/superpowers/specs/2026-04-19-status-line-design.md`
- Status line plan: `docs/superpowers/plans/2026-04-19-status-line.md`
- Model selection spec: `docs/superpowers/specs/2026-04-22-model-selection-design.md`
- Model selection plan: `docs/superpowers/plans/2026-04-22-model-selection.md`
- Interactive managed sessions plan: `docs/superpowers/plans/2026-06-11-interactive-managed-sessions.md`
- Virtual keyboard / textarea scroll explainer (read before touching viewport code in `app.js` / `index.html`): `docs/virtual-keyboard-scroll.md`
