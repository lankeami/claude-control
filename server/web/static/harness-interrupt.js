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
  stop_button: 'stop button',
  permission_timeout: 'permission request timed out',
  workflow_cancel: 'workflow cancelled',
  workflow_timeout: 'workflow step timed out',
};

export function harnessCauseLabel(cause) {
  if (typeof cause !== 'string' || !cause) return 'unknown cause';
  // Never echo an unrecognized cause into the notice (mirrors the Go side's
  // HarnessCause.Valid() check).
  return Object.prototype.hasOwnProperty.call(CAUSE_LABELS, cause) ? CAUSE_LABELS[cause] : 'unknown cause';
}

// A permission timeout sends no ESC: the controller denied one tool call.
export function harnessInterruptNoticeText(cause) {
  const verb = cause === 'permission_timeout' ? 'Denied' : 'Interrupted';
  return `${verb} by controller: ${harnessCauseLabel(cause)}`;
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

// Persisted rows hold JSON {"cause","message"} (recordHarnessInterruptEvent in
// managed_interactive.go). Rows written before that read
// "Interrupted by the claude-controller harness (<cause>): <description>".
export function harnessInterruptFromHistory(m) {
  if (!m || m.role !== 'harness_interrupt') return null;
  const content = typeof m.content === 'string' ? m.content : '';
  let cause = '';
  let detail = content;
  let parsed = null;
  try { parsed = JSON.parse(content); } catch (_) { parsed = null; }
  if (parsed && typeof parsed === 'object' && typeof parsed.cause === 'string') {
    cause = parsed.cause;
    detail = typeof parsed.message === 'string' ? parsed.message : '';
  } else {
    const match = content.match(/harness \(([a-z_]+)\)/);
    cause = match ? match[1] : '';
  }
  return {
    role: 'harness_interrupt',
    cause,
    content: harnessInterruptNoticeText(cause),
    detail,
    msg_type: 'text',
    timestamp: m.created_at,
  };
}

if (typeof window !== 'undefined') {
  window._ccHarnessInterruptFromEvent = harnessInterruptFromEvent;
  window._ccHarnessInterruptFromHistory = harnessInterruptFromHistory;
}
