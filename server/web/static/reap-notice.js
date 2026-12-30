/**
 * Reap notice — turns the idle reaper's SSE event (issue #390)
 *   {"type":"system","reaped":true,"session_id":"...","idle_seconds":N}
 * into the user-facing notice shown in the chat. Any other system event,
 * including ones with fields this build does not know, yields null so the
 * caller treats it as a no-op.
 *
 * Dual-mode: ESM export for tests/Node.js, browser global for app.js.
 */
export function formatIdleDuration(seconds) {
  const s = Math.max(0, Math.floor(Number(seconds) || 0));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return m > 0 ? `${h}h ${m}m` : `${h}h`;
  if (m > 0) return sec > 0 ? `${m}m ${sec}s` : `${m}m`;
  return `${sec}s`;
}

export function reapNoticeText(evt) {
  if (!evt || evt.type !== 'system' || evt.reaped !== true) return null;
  const secs = Number(evt.idle_seconds);
  const idle = Number.isFinite(secs) && secs > 0
    ? `${formatIdleDuration(secs)} idle`
    : 'being idle';
  // Same text the server persists (reapNoticeText in reaper.go).
  const who = typeof evt.session_id === 'string' && evt.session_id
    ? ` (session ${evt.session_id})`
    : '';
  return `Session closed after ${idle} - your next message will resume it${who}`;
}

if (typeof window !== 'undefined') {
  window._ccReapNoticeText = reapNoticeText;
}
