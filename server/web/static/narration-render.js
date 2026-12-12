/**
 * Narration Render — maps narration events (Claude's thinking summaries and
 * per-tool intent lines, emitted by the managed-session transcript tailer)
 * into chat message objects that render as dimmed/secondary entries.
 *
 * Two sources feed the chat:
 *  - live SSE events:  {"type":"narration","source":"thinking"|"tool_intent","text":"..."}
 *  - history rows from GET /api/sessions/{id}/messages, persisted with a
 *    distinct narration msg_type/role (content may be plain text or a small
 *    JSON envelope {"source":...,"text":...}).
 *
 * Dual-mode: ESM export for tests/Node.js, browser global for app.js.
 */

const VALID_SOURCES = ['thinking', 'tool_intent'];

function normalizeSource(source) {
  return VALID_SOURCES.includes(source) ? source : 'thinking';
}

/**
 * Map a live SSE event to a narration chat message, or null when the event
 * is not a renderable narration event.
 */
export function narrationFromSSE(data) {
  if (!data || data.type !== 'narration') return null;
  const text = data.text || data.content || '';
  if (!text) return null;
  return {
    role: 'narration',
    msg_type: 'narration',
    source: normalizeSource(data.source),
    content: text,
    timestamp: data.timestamp || new Date().toISOString(),
  };
}

/**
 * Map a persisted /messages history row to a narration chat message, or null
 * when the row is not a narration row.
 */
export function narrationFromHistory(m) {
  if (!m) return null;
  if (m.role !== 'narration' && m.msg_type !== 'narration') return null;
  let text = m.content || '';
  let source = m.source;
  // Content may be a small JSON envelope {"source":...,"text":...}
  if (text && text[0] === '{') {
    try {
      const parsed = JSON.parse(text);
      if (parsed && typeof parsed === 'object' && parsed.text) {
        text = parsed.text;
        if (parsed.source) source = parsed.source;
      }
    } catch (e) { /* plain text that happens to start with '{' */ }
  }
  if (!text) return null;
  return {
    role: 'narration',
    msg_type: 'narration',
    source: normalizeSource(source),
    content: text,
    timestamp: m.created_at || m.timestamp || new Date().toISOString(),
  };
}

// Browser globals — allow app.js (loaded as a regular script) to call these
// after this module has been loaded via <script type="module">.
if (typeof window !== 'undefined') {
  window._ccNarrationFromSSE = narrationFromSSE;
  window._ccNarrationFromHistory = narrationFromHistory;
}
