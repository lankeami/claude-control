/**
 * Harness interrupt notice (issue #410) — turns the server's
 *   {"type":"harness_interrupt","cause":"turn_limit","message":"..."}
 * SSE event, and the persisted harness_interrupt message row, into a system
 * notice "Interrupted by controller: <cause>". It is a distinct role so a
 * controller-originated ESC never looks like the user rejecting a tool call.
 *
 * Dual-mode: ESM export for tests/Node.js, browser global for app.js.
 */
const CAUSE_LABELS = {
  turn_limit: 'turn limit reached',
  budget_cap: 'budget cap reached',
  stop_button: 'stop button',
  permission_timeout: 'permission request timed out',
  permission_relay_error: 'permission relay failed',
  question_delivery_failure: 'question answer delivery failed',
  session_reaped: 'idle session reaped',
  session_exit: 'session shut down',
  workflow_cancel: 'workflow cancelled',
};

export function harnessCauseLabel(cause) {
  if (typeof cause !== 'string' || !cause) return 'unknown cause';
  return Object.prototype.hasOwnProperty.call(CAUSE_LABELS, cause) ? CAUSE_LABELS[cause] : cause;
}

export function harnessInterruptNoticeText(cause) {
  return `Interrupted by controller: ${harnessCauseLabel(cause)}`;
}

export function harnessInterruptFromEvent(evt, timestamp) {
  if (!evt || evt.type !== 'harness_interrupt') return null;
  const cause = typeof evt.cause === 'string' ? evt.cause : '';
  return {
    role: 'harness_interrupt',
    cause,
    content: harnessInterruptNoticeText(cause),
    detail: typeof evt.message === 'string' ? evt.message : '',
    msg_type: 'text',
    timestamp: timestamp || new Date().toISOString(),
  };
}

// Persisted rows read "Interrupted by the claude-controller harness (<cause>): <description>"
// (recordHarnessInterruptEvent in managed_interactive.go).
export function harnessInterruptFromHistory(m) {
  if (!m || m.role !== 'harness_interrupt') return null;
  const content = typeof m.content === 'string' ? m.content : '';
  const match = content.match(/harness \(([a-z_]+)\)/);
  const cause = match ? match[1] : '';
  return {
    role: 'harness_interrupt',
    cause,
    content: harnessInterruptNoticeText(cause),
    detail: content,
    msg_type: 'text',
    timestamp: m.created_at,
  };
}

if (typeof window !== 'undefined') {
  window._ccHarnessInterruptFromEvent = harnessInterruptFromEvent;
  window._ccHarnessInterruptFromHistory = harnessInterruptFromHistory;
}
