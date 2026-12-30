# Changelog

## 2026-12-30

- [3c4d518](https://github.com/lankeami/claude-control/commit/3c4d518a00ed5ad1e19cdaddce8b33a49dcd805f) Add failing TestHarnessInterruptEvent for harness_interrupt persistence and SSE (#410) (red)
- [97114a5](https://github.com/lankeami/claude-control/commit/97114a5979f3f789c792a80e8ec891fda16b93a5) Add reap-then-resume regression test for interactive sessions (#390)
  TestReapedSessionResumesOnNextMessage drives a real managed.Manager with a fake interactive CLI under a PTY: run a turn, force ReapIdle, send another message, and assert the CLI respawns with --resume <claude_session_id> and streams the reply over the broadcaster.
- [d1c3cf1](https://github.com/lankeami/claude-control/commit/d1c3cf1e0a6c3c9908e735b6e84fb12e7374ac01) Reset activity_state and broadcast reap event when a session is reaped (#390)
  WireReaper's reap callback now sets activity_state=idle and broadcasts {"type":"system","reaped":true,"session_id":...,"idle_seconds":...} carrying only the session ID and idle duration. Covered by TestReaperSetsIdleAndBroadcastsReapEvent.

## 2026-12-29

- [908c39d](https://github.com/lankeami/claude-control/commit/908c39d851de00abc52d38b373fa4b10fc7ba3a2) Lock or settle the question card on every non-retryable 409
  Follow-up to #403 (its remediation commit merged without a fresh review):

## 2026-12-28

- [772c204](https://github.com/lankeami/claude-control/commit/772c2046fe902d6ed07f081c95876430674c5f20) Enlarge desktop shortcut picker grid so it no longer scrolls (#399)
- [3e35b80](https://github.com/lankeami/claude-control/commit/3e35b80314677048b4b22b4887a19327a2a59afc) Ignore stale caret snapshot for insert-mode shortcuts
  The remembered caret was a bare index captured on blur. When the prompt was cleared or refilled programmatically (send, voice, slash commands) without a blur, an insert tap reused the old index and split unrelated text mid-word. Store a { pos, text } snapshot and only honour it when the prompt text still matches; otherwise append to the end.
- [60cdd57](https://github.com/lankeami/claude-control/commit/60cdd57f0083b2ad658c5125efa35e446856232d) Add insert-mode emoji shortcuts that fill the prompt without sending (#394)
  - New shortcut mode `insert` (Settings dropdown "Insert ✎") - Tapping an insert tile inserts its value at the remembered caret (or appends) with single-space padding, keeps the picker open for chaining, and never forces textarea focus (mobile keyboard stays down) - Pure helper window._ccInsertAtCaret in shortcut-insert.js with node tests - Insert tiles styled with a blue outline + blue hover, title "✎ <value>" - Go regression test for insert mode round-trip through settings
- [85ef34c](https://github.com/lankeami/claude-control/commit/85ef34c2eee1b67be68038e4834c0a81f5b2a33c) Add failing test for phone keyboard scroll feedback loop (#391)
  Executes the real visualViewport block from app.js init() against a simulated phone layout with a focused textarea and asserts the scroll handler neither calls window.scrollTo(0, 0) nor re-enters itself.
- [491340c](https://github.com/lankeami/claude-control/commit/491340c73213352d48f869532a39955d77f0d13e) Add explainer for virtual keyboard + textarea scroll behaviour (#391)
  Documents layout vs visual viewport, per-browser visualViewport semantics, iOS ignoring interactive-widget, iPadOS keyboard modes, focus scroll-into-view, resize/scroll feedback loops, emulation limits, and the device testing matrix. Linked from CLAUDE.md; guarded by a Go test.
- [3d33909](https://github.com/lankeami/claude-control/commit/3d33909a99c4cf4b03eea789a878de2442c69a81) Stop viewport handler fighting caret scroll on phone and tablet (#391)
- [4527d98](https://github.com/lankeami/claude-control/commit/4527d98ee373240fbe7743a9cb61c085a7a8d022) Keep iPad document-scroll reset while keyboard is open (#391)
- [ff57396](https://github.com/lankeami/claude-control/commit/ff5739630cf5d869e253d64f02623047c7e4e623) Sample scrollTop and activeElement in textarea capture, add --ref main (#391)
- [7f9d976](https://github.com/lankeami/claude-control/commit/7f9d976facb0e669ce89acfbf1c1d6fd9722b340) Verify fixed build across viewports with focused-textarea screenshots (#391)
- [3cedca9](https://github.com/lankeami/claude-control/commit/3cedca9274f0605c79903f4a67ae1a81b8b234ac) Pin pre-fix capture ref and stop test runs rewriting committed evidence (#391)
- [1e09fa2](https://github.com/lankeami/claude-control/commit/1e09fa2afa0f2834f8101b275745dfa78d356005) Drop dead re-entrancy guard and cover INPUT, contentEditable and blur paths (#391)

## 2026-12-26

- [1ff409a](https://github.com/lankeami/claude-control/commit/1ff409ae3d73006189390b414322d101a495c90b) fix: apply --app-height CSS to all viewports so iPad keyboard doesn't scroll content away
  The --app-height variable (set by JS from visualViewport.height) was only consumed inside @media (max-width: 768px). iPad in landscape is wider than 768px, so the desktop .dashboard used a fixed height: 100vh that doesn't shrink when the on-screen keyboard opens, causing the input area to scroll out of view.
- [46e7fd9](https://github.com/lankeami/claude-control/commit/46e7fd9679c8c951468fa754c81030036df12107) fix: prevent iPad keyboard from scrolling page away from input area (#388)
  The virtual keyboard on iPad causes the browser to scroll the document, pushing the UI off-screen and leaving an empty gap.  Three changes fix this:

## 2026-12-12

- [cfd7140](https://github.com/lankeami/claude-control/commit/cfd7140ee7121aa45411679def76c82f4548509d) test: failing status-line model seeding test (issue #382, TDD red)
  Adds server/web/static/status-line-model.test.mjs, which extracts the real selectSession and startSessionSSE methods from app.js (pr-branch-switch eval pattern) and asserts:
- [e6a9dfe](https://github.com/lankeami/claude-control/commit/e6a9dfe024060356f815e4cf0070fca22968d9fe) test: verify GET /api/sessions includes stored model for managed sessions
  The sessions list endpoint already serializes db.Session directly, whose Model field is tagged json:"model,omitempty" and selected in sessionColumns, so no handler change was needed. This test locks in the contract: a managed session with a stored model returns it in the list response.
- [bcbcd22](https://github.com/lankeami/claude-control/commit/bcbcd22e5469e658181de50079eeb53a071f0941) Add update-claude-models skill and refresh model lineup to current generation
  New project skill (.claude/skills/update-claude-models) fetches the live model list and pricing from platform.claude.com docs and applies them to every hardcoded location (pricing.go, both web UI dropdowns, cost tests).
- [8cd97aa](https://github.com/lankeami/claude-control/commit/8cd97aae7f89b941307be01e598400a23be1120c) feat: render narration messages as dimmed chat entries in web UI (#377)
  Narration events ({"type":"narration","source":"thinking"|"tool_intent"}) arrived on the managed-session SSE stream and existed as persisted message rows, but the UI rendered them nowhere: app.js only displayed text blocks, and fetchManagedMessages filtered narration rows out of history loads.
- [72186ce](https://github.com/lankeami/claude-control/commit/72186ce1c26b546f0fcb29edb3c0af9f056a6749) feat: add narration volume toggle (CLAUDE_CONTROLLER_NARRATION, default on)
  Server-level env guard for narration emission in managed sessions (issue #377, step 6). NarrationEnabled() defaults to on; recognized off values (0/false/off/disabled/no) suppress emission. EmitNarration is the single guard point the transcript narration pipeline routes events through, with tests asserting the toggle suppresses emission.
- [4db126a](https://github.com/lankeami/claude-control/commit/4db126a4be8b9aea3bf47bab2139188987132ae0) fix: harden trust dialog detection and add stuck-dialog watchdog (#376)
  * fix: harden trust dialog detection and add stuck-dialog watchdog (#355)
- [17991db](https://github.com/lankeami/claude-control/commit/17991db95ca29c781907249c10790fa8c293e543) fix: harden trust dialog detection and add stuck-dialog watchdog (#355)
  Three changes to prevent managed sessions from hanging on unresolved TUI dialogs:

## 2026-12-09

- [f8f6a22](https://github.com/lankeami/claude-control/commit/f8f6a22c17732dad3ea62c48c99e01ea5d5d3131) test: expand mobile Files filter verification for issue #371
  Add comprehensive tests verifying the mobile Files tab filter works end-to-end: input element type, placeholder text, visibleFileNodes iteration, computed property wiring, Alpine data initialization, and conditional display gating. All 8 tests pass, confirming the HTML structure and JS data layer are correctly wired.
- [5501264](https://github.com/lankeami/claude-control/commit/55012646d595e503738dd95cba121a470860fecc) feat: add text filter input to mobile Files tab (#371)
  The mobile Files tab was missing the filesTextFilter input that the desktop sidebar provides, making it impossible to filter the file tree on mobile devices. Add the same filter input with clear button, matching the desktop pattern. Includes a test verifying the input exists in the mobile-menu-overlay.
- [5038ada](https://github.com/lankeami/claude-control/commit/5038adae8bb417e6b6fba5ffffa573ce1a5d2add) fix: add text filter input to mobile Skills tab (#371)
  The mobile Skills tab was missing the text search/filter input that the desktop sidebar and mobile Make tab both have. This made it impossible to filter the skills list on mobile, which is especially painful with 50+ skills.

## 2026-12-02

- [42ea2c6](https://github.com/lankeami/claude-control/commit/42ea2c6e609918fae4a8b1760c2eceaf9a33d232) feat: add /api/filebrowser and /api/filebrowser/content endpoints with tests
  Add a file browser API scoped to managed session CWDs. The listing endpoint returns files and subdirectories, excludes hidden files by default (overridable with ?hidden=true), and rejects path traversal and symlink escapes with 403. The content endpoint reads text files with binary detection and 1MB truncation.
- [32b69e9](https://github.com/lankeami/claude-control/commit/32b69e9570ed493a2abea2022e5e0ceed5da5540) feat: add file browser Alpine.js component with tests
  Extract file tree logic from app.js into a testable file-browser.js module with pure functions for building directory trees, filtering, flattening visible nodes, and classifying file types. Fixes a commonPrefix bug where the shared directory was incorrectly trimmed one level up.

## 2026-12-01

- [0d0157c](https://github.com/lankeami/claude-control/commit/0d0157c549c71fd0038c830664b18bff0267c835) fix: interrupt signals session regardless of agent status; add scope field
- [24f0cdb](https://github.com/lankeami/claude-control/commit/24f0cdb823a7821b9793d3f9e596b9ea737ff03c) feat: surface parse errors and incomplete-transcript warning in detail panel
- [9ff6571](https://github.com/lankeami/claude-control/commit/9ff65719cef16b91e31432495e72596c637d60ec) Fix: use lowercase cache_write/cache_read in token summary.
- [733177e](https://github.com/lankeami/claude-control/commit/733177e851154f37ee473af9f45d7e0215daa53b) feat: add detail panel rendering (tool trace, transcript, errors tabs)
- [6544fa4](https://github.com/lankeami/claude-control/commit/6544fa433d28a7292dc916c688a9426c992d6293) feat: add detail panel structure with tabs (tool trace, transcript, errors)
  Adds transcript-viewer.js, a Details toggle per workflow agent, loading/404/408/error states.
- [5b0fd89](https://github.com/lankeami/claude-control/commit/5b0fd897012dea01d6589aadc74178b46f7f7116) feat: add card UI with tool badges, token summary, timing, and interrupt button
- [44db535](https://github.com/lankeami/claude-control/commit/44db53537d624d90fab291dafd89a37c5d51d59c) feat: add GET /api/workflows/{runId}/agents/{agentId}/transcript endpoint
- [b6166fd](https://github.com/lankeami/claude-control/commit/b6166fd0d8581ee382d1265c536ab069575e848e) chore: clarify malformed content array parse error wording
- [b43dcdc](https://github.com/lankeami/claude-control/commit/b43dcdc3d65d74bf0e0f88a9a554bc9f634c8767) fix: transcript parser returns partial data on timeout, surfaces malformed content, robust timing and token handling
- [aad2d72](https://github.com/lankeami/claude-control/commit/aad2d726d1bd555d4c71fa9af8d703ee6a446abd) feat: add agent interrupt API and signal handling
- [dec7383](https://github.com/lankeami/claude-control/commit/dec7383355799f515da400b0c2afd449b77971c1) feat: extend WorkflowAgentStatus with card summary data (tools, tokens, timing)
- [9d9bf05](https://github.com/lankeami/claude-control/commit/9d9bf0553ed5baed8531ea04ece5d18163eee7e0) feat: add transcript parser with JSONL parsing and soft error handling

## 2026-11-30

- [6ea01cd](https://github.com/lankeami/claude-control/commit/6ea01cd0adad1bef6b72179d30e632004dcc9874) feat: add skill enforcement mode toggle to web UI session settings (#362)
  Add a session-level `skill_enforcement_mode` column (structural/prompt/off) with DB getter/setter, a PUT API endpoint, and a select dropdown in the managed session header bar. Structural mode (default) will block non-Skill tool calls via PreToolUse hook until the skill is invoked; prompt mode translates cleanly without blocking; off passes through unchanged.
- [5c7e068](https://github.com/lankeami/claude-control/commit/5c7e068342dd57ff96144a7f3c433ef875c27cea) feat: route pre_tool_use hook-signal event to RunPreToolUse (#362)
  Add pre_tool_use case in main.go hook-signal subcommand routing so that the shell fast-path catch-all PreToolUse hook reaches RunPreToolUse when a skill-enforcement flag file is present. The flag path is computed from the session ID via managed.SkillEnforcementFlagPath.
- [4c8d984](https://github.com/lankeami/claude-control/commit/4c8d984b21640ae84857b9463eaa5f9c29e1b692) feat: wire skill enforcement into managed_interactive.go (#362)
  Apply clean translation and write flag file based on session enforcement mode when a user sends a /skillname invocation in a managed interactive session.
- [45cec2c](https://github.com/lankeami/claude-control/commit/45cec2c76bd27f53167ef4b60a4dfa69c7ad2b75) feat: add catch-all PreToolUse hook with shell fast-path for skill enforcement (#362)
  Add SkillEnforcementFlagPath() to compute the per-session flag file path, and update WriteSessionSettings to emit a second PreToolUse hook entry (catch-all, no matcher) alongside the existing AskUserQuestion hook.
- [d2297e5](https://github.com/lankeami/claude-control/commit/d2297e57d126de79381b0825a45de9d65c609f51) feat: add RunPreToolUse to hooksignal for skill enforcement (#362)
  Add RunPreToolUse function that handles the pre_tool_use hook event for structural skill enforcement. When a flag file exists, non-Skill tool calls are blocked with a message directing the model to call the Skill tool first. When Skill is called, the flag file is deleted (enforcement satisfied) and execution passes through. No flag file means pass-through (the normal case for sessions without enforcement).
- [5912b22](https://github.com/lankeami/claude-control/commit/5912b223daed43d557bfd5666c7d2127da977317) test: add failing tests for clean skill enforcement translation (#362)
  TDD red phase for issue #362 step 3: write failing tests that verify CleanTranslation produces natural language without injection-flagged words (MANDATORY, non-negotiable, MUST, etc.), and that the three enforcement modes (structural/prompt/off) behave correctly.
- [1de10f5](https://github.com/lankeami/claude-control/commit/1de10f5f08cbf3eb30b063d66929bef14972ed2a) feat: add CleanTranslation and flag file management for skill enforcement (#362)
  Rewrite skill_enforcement.go with: - CleanTranslation(skillName, args): converts /skillname invocations into natural-language Skill() call instructions without injection-flagged language (no MANDATORY/non-negotiable/MUST/DO NOT SKIP) - Flag file write/read/delete functions using managed.SessionDir for consistent per-session path layout - ApplySkillEnforcement: three-mode dispatch (structural/prompt/off) - Preserved ParseSkillInvocation and skillNamesForCWD from original
- [3a997d2](https://github.com/lankeami/claude-control/commit/3a997d2573f8334a14dc25cb999f4592bb0d45d0) feat: add skill_enforcement_mode column to sessions table with getter/setter
  Add TEXT NOT NULL DEFAULT 'structural' column to sessions table for configuring skill enforcement behavior per session. Includes: - Migration (ALTER TABLE ADD COLUMN) - Session struct field + scan/column updates - GetSkillEnforcementMode/SetSkillEnforcementMode store methods - COALESCE fallback for pre-migration rows - Rebuild table definition updated for consistency - Tests covering default values, getter/setter round-trip, hook sessions, and pre-migration row handling

## 2026-11-27

- [f08a0e4](https://github.com/lankeami/claude-control/commit/f08a0e4ce4aac52070ab98499b45778079882ebf) feat: add IsInteractiveCommand detector for managed session stdin warnings
  Add IsInteractiveCommand(cmd) function that identifies commands requiring interactive stdin input (aws configure, ssh, passwd, mysql -p, REPLs, editors, etc.) which cannot work in managed PTY sessions. Includes test coverage for both interactive and safe command patterns.
- [e75fd0a](https://github.com/lankeami/claude-control/commit/e75fd0a693dcd45bdc3671de8754976f90d235e9) feat: inject API-level warning for interactive stdin commands in managed sessions
  Detect when a user sends a "!" prefixed shell command that requires interactive stdin (aws configure, ssh, vim, mysql, python REPL, etc.) and inject a warning into the SSE stream before execution. The managed session PTY relay cannot forward interactive prompts, so the user sees the warning immediately rather than waiting for the command to hang.

## 2026-11-26

- [33aaecf](https://github.com/lankeami/claude-control/commit/33aaecfcba90a92e3257405156ed6ec98a54dd25) fix: prevent managed session wedge from CLAUDE_CODE_CHILD_SESSION inheritance and trust dialog race
  Root cause: when the server runs inside a Claude Code session, managed processes inherit CLAUDE_CODE_CHILD_SESSION=1, which silently disables transcript saving — the CLI processes prompts correctly but never creates a transcript file, so the server never sees responses.

## 2026-11-25

- [c86dd85](https://github.com/lankeami/claude-control/commit/c86dd85724264cf1f14d2589626516459b8ee26b) fix: add safety net to prevent managed sessions stuck at working state
  The interactive goroutine deferred function now checks if activity_state is still working on exit and resets it to waiting with a done event. This prevents sessions from becoming permanently unresponsive when the goroutine exits without the normal state transition (e.g. panic, deadlock, or unknown race condition). Also adds diagnostic logging for slash command flow to help identify root cause if the issue recurs.

## 2026-11-24

- [b8e193e](https://github.com/lankeami/claude-control/commit/b8e193e2cbe77f16f68bbd8e4a8be314adbaa3b8) fix: prevent managed session hang when slash commands echo to transcript
  The local command fallback in waitForTurnEnd required !turn.submitted() to fire, but CLI slash commands like /reload-skills echo as a user entry in the transcript, making submitted() true and disabling the fallback. Since no Stop hook fires for local commands, the session hung in "working" state permanently.
- [bcb8819](https://github.com/lankeami/claude-control/commit/bcb881946070ad22885d1e3d9eccbf0045c97e6b) fix: use overflow:clip instead of position:fixed for iOS keyboard scroll (#347)
  The previous fix (position:fixed on html/body) made things worse on iOS Safari -- fixed positioning creates a visual viewport context that shifts when the keyboard opens, hiding the textarea entirely.
- [c857d3e](https://github.com/lankeami/claude-control/commit/c857d3e282dfa82d9ef04ebb5fadb37969e4ca5c) fix: prevent mobile body scroll when iOS keyboard opens (#347)
  Add position:fixed + overflow:hidden + overscroll-behavior:none on html,body in the mobile media query so Safari cannot scroll the document when the textarea receives focus and the virtual keyboard opens. This is a preventive CSS fix that replaces the need for any reactive scrollTo(0,0) snap-back.
- [2293895](https://github.com/lankeami/claude-control/commit/22938957fa718d6bf6373da41e2fe42fac1d11b5) feat: track worktree CWD changes in sidebar file tree
  When Claude Code enters a worktree mid-session (via EnterWorktree tool), the sidebar file tree, git status, and all sidebar sections now reflect the worktree state instead of the original repo.

## 2026-11-23

- [1e15405](https://github.com/lankeami/claude-control/commit/1e1540558ea41ef1e0a5bd1bf37d93dcf1529c1c) fix: auto-dismiss trust-this-folder dialog in drain goroutine (#344)
  The trust-this-folder dialog could appear after waitReady had already declared quiescence, causing the managed session to hang silently. Add autoHandleDialogs to the PTY drain loop so blocking TUI dialogs (trust folder, welcome splash) are detected and dismissed immediately regardless of quiescence state.

## 2026-11-20

- [b369377](https://github.com/lankeami/claude-control/commit/b3693775539e96990e1a051796f5fb2df97dd30f) fix: prevent mobile keyboard from shifting entire viewport to top
  When the virtual keyboard opened on mobile, the whole window shifted up and the text area became barely visible at the top of the screen.

## 2026-11-16

- [b11d26a](https://github.com/lankeami/claude-control/commit/b11d26ace3c5943b195ac361d5cfa4ec07d2f37b) fix: make PR/issue search match author names and issue numbers, not just titles
  Switch from server-side GitHub search API to client-side filtering against a cached list of up to 100 items. Search now matches against title, author login, and issue/PR number instantly without API round-trips.

## 2026-10-17

- [c2cb911](https://github.com/lankeami/claude-control/commit/c2cb91160fb6e07f0089d3ac829e23cc1427ffce) fix: track per-question selections in multi-question AskUserQuestion cards
  Two bugs: (1) clicking any option immediately marked the entire card as answered and sent a single answer, so multi-question prompts hung waiting for remaining answers; (2) msg.selectedOption was a flat int shared across all questions, so selecting Q1 option 0 also highlighted Q2 option 0.

## 2026-10-16

- [1252e61](https://github.com/lankeami/claude-control/commit/1252e61d78ce79669d03442858425c62a1a88c46) feat: add BG toggle button for backgrounding shell commands
  Adds a BG button next to the $ shell toggle that appears in shell mode. When active, any shell command sent runs with background: true (no timeout). Reuses existing shell-toggle-btn styling with green active state.
- [0228a8e](https://github.com/lankeami/claude-control/commit/0228a8ecb9b5c8af6d82b63e790139024e4b8565) fix: run make commands in background to prevent shell timeout
  Make targets triggered from the sidebar play button now execute with background: true, which skips the 30-second shell timeout entirely. The process runs until completion with output streamed live via SSE.

## 2026-10-14

- [2027743](https://github.com/lankeami/claude-control/commit/20277439304bceac58426c84e9ffdc31d1f83eae) plan: reconcile status after resume — all 5 tasks already complete
- [2dce66e](https://github.com/lankeami/claude-control/commit/2dce66e1e086746b7c726e09c3ea99b6a06a5578) plan: add status lines

## 2026-10-13

- [c4c57d5](https://github.com/lankeami/claude-control/commit/c4c57d509b9048a60e4837d90a56877018777158) fix: replay mod state on SSE connect so token bar shows on page load
  The mod bar (token/cost panel) only appeared after a turn completed while the client was connected. Late-connecting clients (page refresh, new tab) never saw it until the next turn finished. Replay the current mod state during SSE stream setup, alongside pending questions and workflow snapshots.
- [1b8392b](https://github.com/lankeami/claude-control/commit/1b8392bf1108457fc1b26b8b26071d2d7eb638d2) feat: cumulative token tracking via transcript tailing
  Add server-side cumulative token tracking for managed sessions. Token counts are accumulated from the transcript tailing callback across all turns and emitted as a mod_state event after each turn completes. The token panel shows cumulative input/output tokens and cost in the mod bar without any external scripts or hooks.
- [0d30790](https://github.com/lankeami/claude-control/commit/0d307900c1b29e1024f29e03d69469090b8f3533) fix: replace await import with promise-based import in SSE handler
  app.js is loaded as a regular defer script, not a module, so await is illegal inside the non-async onmessage callback. This parse error silently killed the entire script, preventing Alpine from initializing and rendering a white screen.
- [4e7764b](https://github.com/lankeami/claude-control/commit/4e7764b0393e2f7e1e2cdfcb946b74df87b67319) docs: add mod panel usage guide, visual test, and screenshot
  Add documentation for creating and importing mod panels, a standalone HTML visual test page that exercises mod-bar.js rendering, and a Playwright-verified screenshot showing the bar and pane layout.
- [8184ed5](https://github.com/lankeami/claude-control/commit/8184ed57c1827d317ab11ce799582f54bb528786) feat: research and prototype mod rendering in Controller web UI (#309)
  Research how Claude Code mods render UI and prototype bringing that rendering into the Controller web UI. Includes:

## 2026-10-08

- [4cf0155](https://github.com/lankeami/claude-control/commit/4cf0155f0b78ac6256220bc65cf7770657b73d2b) fix: show session name on pipeline runs and remove inline chat cards
  Pipeline run entries in the sidebar now show the session name instead of generic "Agent Pipeline". Clicking a pipeline run navigates to the owning session before opening the run detail view. Removed the redundant inline workflow cards from the chat area since the sidebar Pipeline Runs section already covers this.
- [6b10788](https://github.com/lankeami/claude-control/commit/6b10788b4a7aab10b21e53c4ae7a67f8b50cf1f0) fix: use journal label and meta description for pipeline agent cards
  Agent cards in the pipeline run view showed the workflow harness preamble instead of meaningful labels. Now reads label from the journal started entry first, falls back to meta.json description, then transcript prompt text as last resort. Also surfaces phase field from journal for UI grouping.

## 2026-10-05

- [d0bc1fd](https://github.com/lankeami/claude-control/commit/d0bc1fde62f164fed6ddd0da77ca066b312511fd) Fix workflow run discovery bugs: transcript rotation and stale runs (#307)
  - Re-derive the workflows sidecar dir when the tailed transcript path changes: SetTranscript now cancels and restarts the tail + workflow watcher on path rotation instead of no-opping forever (tailStarted guard kept for same-path idempotency). - Mark a run stale when its journal.jsonl (or the run dir itself, for zero-agent runs) has not been modified for over 10 minutes while agents are still incomplete (WorkflowRunStaleAfter). - Surface the stale status distinctly in the web UI pipeline runs list: dedicated pill style, label, and sort order.
- [6a6d975](https://github.com/lankeami/claude-control/commit/6a6d9757c2e594907a3d7572566558ff53baa024) feat: open pipeline run detail as chat-pane takeover (#305)
  Clicking a run in the Pipeline Runs sidebar now takes over the main chat pane with a detail view (same pattern as session selection), replacing the old bottom-of-chat panels. The view shows a running activity log — live-polled while the pipeline is running, final log once finished — for both DB-backed pipeline runs and Claude Workflow tool runs. New pipeline-run-view.js module carries the testable takeover/log/poll state helpers (node:test coverage), with embedded-FS and markup assertions in web_test.go.

## 2026-10-02

- [bbc8ee4](https://github.com/lankeami/claude-control/commit/bbc8ee4c500845920c5c2719b1d34b149dab6078) fix: validate PR head branch name before building checkout prompt
  The branch name comes from the PR head ref, which any PR author controls. Reject names with shell/prompt metacharacters, leading dashes, or path traversal before interpolating into the session prompt. Flagged by automated security review of #303.

## 2026-10-01

- [1e99489](https://github.com/lankeami/claude-control/commit/1e99489d9c493398c75b7639e5e7034da6e48432) fix: proper pill badges for pipeline status with icon + text labels
  Replace icon-only badges with icon+text pills (⟳ running, ✓ done, ✕ failed, ⊘ cancelled, ⏸ paused) that match the existing managed badge styling. Centralized via pipelineStatusLabel() helper.
- [42c5b58](https://github.com/lankeami/claude-control/commit/42c5b58a929fceed4568e29dab75d44b83a757d6) fix: replace pipeline status text badges with icon-only pills
  Use ⟳ (running), ✓ (completed), ✕ (failed), ⊘ (cancelled), ⏸ (paused) icons in colored pills instead of text labels. Centralized via pipelineStatusIcon() helper. Updated all 5 badge locations: sidebar list, workflow progress panel, compact bar, detail panel, and pipeline run detail panel.
- [554783e](https://github.com/lankeami/claude-control/commit/554783e2aa17fab87dcc6cd5f9ee1880b802b34e) feat: show workflow tool runs in left sidebar Pipeline Runs section
  Bridge SSE-based toolWorkflowRuns into the pipelineRuns sidebar as synthetic entries so running/completed autoship pipelines are visible and clickable. Selecting one opens a detail panel with agent progress, status badges, and result links. Auto-selects on first appearance and auto-scrolls as agents complete.
- [e3f1728](https://github.com/lankeami/claude-control/commit/e3f172802ec9953ed374e3ee69aa016ce46e67c4) Add live visibility for Claude Code Workflow tool runs in web UI (#294)
  Managed sessions that invoke the built-in Workflow tool (autoship etc.) do their work in subagents whose transcripts land in a sidecar directory the controller never read. This adds:
- [2f95a23](https://github.com/lankeami/claude-control/commit/2f95a23c2068f27b39f7b4cdacc50cb88b697b9b) fix: align right sidebar styling with left sidebar for visual consistency
  Match .issue-row, .file-tree-item, and section headers to .session-item styling: padding, border-radius, gap, background, hover, font-size, and transition values now use the same tokens across both sidebars.

## 2026-09-30

- [7a6d0fa](https://github.com/lankeami/claude-control/commit/7a6d0fad22decb232618ddef0a75071ba6aa7128) fix: add hover styles to pipeline run items and clear-finished button
  Pipeline detail items and the Clear finished link had no hover feedback. Added .pipeline-item and .section-action CSS classes with proper :hover rules instead of relying on inline @mouseenter/@mouseleave handlers.
- [734f3b4](https://github.com/lankeami/claude-control/commit/734f3b496c65960241be0c74b0201c842010a338) fix: swap skill row icons to command symbol and window icon
  Use ⌘ for run and ⧉ for inspect per user preference.

## 2026-09-25

- [9d7fb49](https://github.com/lankeami/claude-control/commit/9d7fb49bbdc566dbf4e88c6d24903dc10dc11950) fix: add clear finished runs, link items to sessions, show session names
  Addresses remaining pipeline run UX gaps: - Clear finished button in sidebar header deletes completed/failed/cancelled runs - DELETE endpoint for individual runs and POST clear-finished for bulk - Pipeline run items are clickable when they have a session_id, navigating to that session so you can see what the model is doing - Items show the session name next to the feature label - Items show a chevron affordance when linked to a session
- [8fc06c7](https://github.com/lankeami/claude-control/commit/8fc06c739ce7f89c00c1e1bc40e9a49a25937330) fix: auto-complete pipeline runs, add project context, improve discoverability
  Pipeline runs previously stayed in running forever because nothing marked the parent run complete when all items finished. This was due to autoship using Claude Code JS Workflow tool (client-side) rather than the server-side RunParallel method that had completion logic.

## 2026-09-21

- [a9eb875](https://github.com/lankeami/claude-control/commit/a9eb8757ed8f0837b4e873bfb80689f4d81feb94) fix: shell mode input starting with / bypasses executeShell
  The slash command check in handleInput() ran before the shellMode check, so any shell command starting with / (like absolute paths) was intercepted as a slash command and sent as a prompt instead of being executed as a shell command. Moved the slash command check inside the else branch so shellMode takes priority.
- [96f53af](https://github.com/lankeami/claude-control/commit/96f53aff6a22721e0bcd190110a02533f777ffe5) fix: add delivery confirmation and send mutex to SendPrompt
  SendPrompt was fire-and-forget — writing to the PTY without confirming the CLI consumed the input. Unconsumed bytes accumulated in the kernel buffer and concatenated with the next prompt. Now SendPrompt serializes via a per-process mutex, detects stale unconsumed input (clearing with ESC + Ctrl-U before the new prompt), and waits for PTY output change as delivery confirmation.

## 2026-09-20

- [26b230c](https://github.com/lankeami/claude-control/commit/26b230cb5157f87d38f32d702d955110bf72f3c3) feat: add pipeline runs UI and parallel workflow execution (#283)
  Bridge autoship parallel orchestration to the web UI via a new pipeline_runs system. The Workflows sidebar was always empty during autoship runs because autoship uses Claude Code's Workflow tool (JS orchestration) which never writes to the workflows SQLite table.

## 2026-09-16

- [7767338](https://github.com/lankeami/claude-control/commit/7767338b18bc6baad6eed7e66be53a7274fe071a) fix: dismiss welcome splash screen and clean up prompt-failed turn end
  Two fixes for interactive managed sessions:

## 2026-09-10

- [42ccd11](https://github.com/lankeami/claude-control/commit/42ccd11c070d80abf0b7284b5cf330ebb08dffad) fix: parse thread ID from nested response.thread.id
  thread/start returns {thread: {id: ...}, model: ..., ...} not a flat {id: ...}. ThreadID was empty, causing turn/start to fail with "invalid thread id: invalid length". Also remove debug logging.
- [d0952ae](https://github.com/lankeami/claude-control/commit/d0952aec8897a2498867e6107a16b0b693e65048) fix: align Codex app-server integration with current protocol (#279)
  - Wire CODEX_BIN env var in main.go (was defined on Config but never set) - Send initialize handshake before any other JSON-RPC method - Store thread ID from thread/start response, pass it to turn/start - Fix turn/start params: threadId + input array instead of bare message - Wait for turn/completed notification instead of treating RPC response as completion - Fix item/agentMessage/delta: read delta field, not text - Fix item/started: parse nested item object with type-specific fields (commandExecution, mcpToolCall, dynamicToolCall, fileChange) - Add item/completed and turn/completed notification adapters - Replace token_count listener with thread/tokenUsage/updated - Handle item/commandExecution/requestApproval and item/fileChange/requestApproval with accept/decline responses - Update all tests for new protocol shapes

## 2026-09-09

- [283dee8](https://github.com/lankeami/claude-control/commit/283dee8d22ec6250eb629cd2d4352f70477bf03d) feat: add clear button to session search filter (#277)
  Wrap both desktop and mobile session filter inputs in a positioned container with an X button that clears sessionFilter on click. Button only appears when filter text is present.

## 2026-09-01

- [5f656d2](https://github.com/lankeami/claude-control/commit/5f656d2250818016f99c0862d689a1870400666a) fix: hide model label from mobile header (already in bottom bar)
  On mobile web, the model name (e.g. "claude-opus-4-6") was displayed in the top header bar, overlapping the project/session name. The model is already accessible via the selector dropdown in the bottom input toolbar, so hide the header label on mobile viewports.

## 2026-08-21

- [7bd6563](https://github.com/lankeami/claude-control/commit/7bd65632d686ef00b22f79c12ecf9e894f9cf4bc) feat: add agent picker and per-session agent visibility to web UI and iOS app (#262)
  Expose agent switching to end users: the new-session modal gains a Claude/Codex radio selector, session list cards show a purple badge for non-claude agents, and the session detail header surfaces the agent and model/provider string.
- [2186675](https://github.com/lankeami/claude-control/commit/218667594ff63c76338ef1be8eeb6b39a9dc275a) feat: add agent-selection seam to managed sessions (#260)
  Add an `agent` field on managed sessions ("claude" default, "codex") threaded from DB through the create-session API into server/managed/, where process spawn dispatches by agent. Claude sessions keep the existing interactive/print backends unchanged; codex routes to a stub that returns a not-implemented error for the follow-up issue to fill in.

## 2026-08-15

- [8736ab4](https://github.com/lankeami/claude-control/commit/8736ab4df8d9bbfc91d0def436b12bc76072869b) fix: resolve /reload-skills stall by adding local command fallback timeout
  Slash commands processed locally by the CLI (e.g. /reload-skills) never trigger a Stop hook or produce transcript activity, so waitForTurnEnd blocked indefinitely. Adds a 5s fallback: if a slash command produces no transcript echo or assistant activity within the timeout, the turn ends cleanly without waiting for a Stop hook.

## 2026-08-12

- [5343d29](https://github.com/lankeami/claude-control/commit/5343d290f0a876bb3d528d29156aaba0d2e125b1) Spike: evaluate OpenRouter for Claude Code / Codex agent switching (#259)
  Research doc with conditional-GO recommendation (agents native, OpenRouter optional per-agent config), PoC artifacts from Codex CLI 0.147.0 under PTY, and links to execution issues #260-#262.

## 2026-08-11

- [90113dd](https://github.com/lankeami/claude-control/commit/90113dd877fd8a97b3251584d5757f30d478ff84) fix: make managed AskUserQuestion option buttons clickable
  The option buttons bind :disabled="msg.answered". The question message was pushed without an `answered` key at all, and Alpine renders the buttons disabled when the bound property is absent — so the card showed but no answer could be selected (the "unable to select the answers" report). Initialize answered:false on the message so the buttons are enabled until the question is actually answered.
- [887c065](https://github.com/lankeami/claude-control/commit/887c0658b643199b580f9e4310245440c034b6c8) fix: dedup managed AskUserQuestion cards by tool_use_id
  Two front-end paths create a question card from the same tool call: the typed pending_question SSE event (real-time, from the PreToolUse hook) and the raw assistant tool_use block. In the interactive backend the CLI buffers the AskUserQuestion transcript entry until the question resolves, so the second path fires at resolution and pushes a stale, unanswerable duplicate carrying the same tool_use_id — the "2 of the same questions" bug.

## 2026-08-10

- [fc36b74](https://github.com/lankeami/claude-control/commit/fc36b74482cd288460a05638312b8da9b82b22dd) feat: add /release skill for minor-bump-by-default GitHub releases
  Adds .claude/skills/release/SKILL.md: finds the previous v* tag, bumps the minor version unless an explicit version is given, runs pre-flight checks (on main, clean tree, up to date with origin), tags main, and publishes a categorized release via gh.
- [674c2de](https://github.com/lankeami/claude-control/commit/674c2de4b701b4fe391e66d011595ed96ddda0a6) feat: support multiple sessions per repo via worktrees with confirm prompt
  When creating a session for a repo that already has one, the web UI now asks: Yes opens a new session in a fresh git worktree with a distinct name; No selects the existing session. Server accepts worktree+name on POST /api/sessions/create and runs git worktree add; plain duplicate creates still 409.
- [c8294be](https://github.com/lankeami/claude-control/commit/c8294becb76309c918c77d153c0c27068e7cff82) fix: cron scheduler fires at stale-timezone wall-clock times (#250)
  Two compounding defects made scheduled tasks fire hours late after the machine's timezone changed while the server was running:
- [fdca53b](https://github.com/lankeami/claude-control/commit/fdca53b2203790bdead9379f350d8589047d074f) fix: unwedge managed sessions after an unknown slash command (#248)
  Two changes: - SendPrompt writes ESC before the bracketed paste, closing any leftover TUI overlay (e.g. the slash-command suggestion dropdown an unknown command leaves open) that would otherwise swallow the paste. - The transcript watcher now recognizes the CLI's "Unknown command: /foo" system entry, surfaces a specific error naming the command, and finishes the turn cleanly instead of hanging until the generic "Prompt submission not confirmed" warning.

## 2026-08-06

- [e86a12f](https://github.com/lankeami/claude-control/commit/e86a12fe3490c358ab29727e7e06e8b8a1b6a27e) fix: stay silent on AskUserQuestion in PermissionRequest hook (#245)
  The generated per-session settings wire the PermissionRequest hook with no matcher, so it fired for AskUserQuestion too, relaying it to the web UI as an Allow/Deny card and blocking the TUI question dialog. The question card only appeared after interrupting the session.

## 2026-08-05

- fix: autoship runner crashes under `set -euo pipefail` (#243)
  Two shell bugs: (1) `write_autoship_save_point` glob on empty `.claude/save-points/` exits 2 under pipefail — added `|| true` guard matching `purge_autoship_save_point`. (2) `record_checkpoint` trips `set -u` on missing 4th arg and emits trailing-comma JSON on empty arg — default with `${4:-}` and conditionally omit the metadata field.
- [9a3d286](https://github.com/lankeami/claude-control/commit/9a3d286987eb6bde6140bbb65c9e73855afe12bb) fix: mobile menu header shows session title instead of app name (#241)
  The mobile side-menu overlay header was hardcoded to "Claude Controller". It now binds the selected session's display name via the existing sessionName() helper, falling back to the app name when no session is selected.
- [b0ab189](https://github.com/lankeami/claude-control/commit/b0ab189ee1e08af55a3d3388ca4c7d1d9499607f) fix: theme-aware session/task row background for dark mode (#239)
  .session-item hardcoded rgba(255,255,255,0.7) (the light-theme watermark scrim from b01d074), which rendered light-gray cards under light text in dark mode. Move the value to an --item-bg variable with a dark override so mobile session and task lists are readable in both themes.

## 2026-08-01

- [0eb693f](https://github.com/lankeami/claude-control/commit/0eb693f5ef7401683f01d4b392f79adf848fca27) fix: mobile skills tab parity with desktop (#236) (#237)
- [2c8896d](https://github.com/lankeami/claude-control/commit/2c8896d8d7ccd03f1f6a9494698f919de80a727b) feat: add author and last-updated time to PR list items (#234) (#235)

## 2026-07-28

- [77ed033](https://github.com/lankeami/claude-control/commit/77ed033e1e4166321f33b81bbf9ae4130b1a0fc6) feat: add shell-mode support for shortcuts (#233)
- [b3cf9b4](https://github.com/lankeami/claude-control/commit/b3cf9b44f97755b37bc2b3bfc47f4e23e5fe0add) feat: show open PR link before branch name in git status bar (#231)
