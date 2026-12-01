/**
 * Transcript viewer — detail panel for one workflow agent's parsed transcript.
 *
 * Consumes GET /api/workflows/{runId}/agents/{agentId}/transcript (ParsedTranscript).
 * This module owns the panel structure (tabs, loading, error states); the tab
 * bodies (renderToolTrace / renderTranscript / renderErrors) are intentionally
 * minimal here and are filled in by the next task.
 *
 * Dual-mode: ESM export for tests/Node.js, browser global for app.js.
 */

export const DETAIL_TABS = [
  { id: 'tool-trace', label: 'Tool Trace' },
  { id: 'full-transcript', label: 'Full Transcript' },
  { id: 'errors-tab', label: 'Errors' },
];

function esc(s) {
  return String(s == null ? '' : s)
    .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}

/**
 * Normalize an API payload into { toolCalls, messages, errors, parseErrors }.
 * The Go server emits snake_case (tool_calls, parse_errors, duration_ms);
 * camelCase is accepted too. Arrays are always arrays.
 */
export function normalizeTranscript(raw) {
  const t = raw || {};
  const arr = (...vals) => { for (const v of vals) if (Array.isArray(v)) return v; return []; };
  return {
    toolCalls: arr(t.toolCalls, t.tool_calls).map((c) => ({
      ...c,
      durationMs: c.durationMs ?? c.duration_ms,
      tokensUsed: c.tokensUsed ?? c.tokens_used,
    })),
    messages: arr(t.messages),
    errors: arr(t.errors),
    parseErrors: arr(t.parseErrors, t.parse_errors),
  };
}

// Tab bodies: placeholders with a count; detailed rendering is added later.
export function renderToolTrace(toolCalls) {
  const n = (toolCalls || []).length;
  return n ? '<div class="tab-placeholder">' + n + ' tool call' + (n === 1 ? '' : 's') + '</div>'
           : '<div class="tab-empty">No tool calls</div>';
}

export function renderTranscript(messages) {
  const n = (messages || []).length;
  return n ? '<div class="tab-placeholder">' + n + ' message' + (n === 1 ? '' : 's') + '</div>'
           : '<div class="tab-empty">No messages</div>';
}

export function renderErrors(errors) {
  const n = (errors || []).length;
  return n ? '<div class="tab-placeholder">' + n + ' error' + (n === 1 ? '' : 's') + '</div>'
           : '<div class="tab-empty">No errors</div>';
}

/** Full panel HTML (string form; the live UI renders the same pieces via Alpine). */
export function renderDetailPanel(transcript, activeTab) {
  const t = normalizeTranscript(transcript);
  const active = DETAIL_TABS.some((x) => x.id === activeTab) ? activeTab : DETAIL_TABS[0].id;
  const bodies = {
    'tool-trace': renderToolTrace(t.toolCalls),
    'full-transcript': renderTranscript(t.messages),
    'errors-tab': renderErrors(t.errors),
  };
  const counts = { 'tool-trace': t.toolCalls.length, 'full-transcript': t.messages.length, 'errors-tab': t.errors.length };
  const warn = t.parseErrors.length
    ? '<div class="parse-warning">' + t.parseErrors.length + ' line(s) could not be parsed</div>' : '';
  return '<div class="transcript-panel">'
    + '<div class="tab-bar">'
    + DETAIL_TABS.map((x) => '<button class="tab-btn' + (x.id === active ? ' active' : '') + '" data-tab="' + x.id + '">'
        + esc(x.label) + ' (' + counts[x.id] + ')</button>').join('')
    + '</div>' + warn
    + DETAIL_TABS.map((x) => '<div id="' + x.id + '" class="tab-content' + (x.id === active ? '' : ' hidden') + '">' + bodies[x.id] + '</div>').join('')
    + '</div>';
}

/**
 * Fetch a transcript. Resolves to { data, partial, error }:
 *  - 200: data
 *  - 404: data null, no error (transcript not written yet)
 *  - 408: data (partial, may be empty) + partial=true
 *  - other / network failure: error message
 */
export async function fetchAgentTranscript(fetchFn, apiKey, runId, agentId) {
  const url = '/api/workflows/' + encodeURIComponent(runId) + '/agents/' + encodeURIComponent(agentId) + '/transcript';
  try {
    const resp = await fetchFn(url, { headers: { Authorization: 'Bearer ' + apiKey } });
    if (resp.status === 404) return { data: null, partial: false, error: null };
    if (resp.status === 408) {
      let body = null;
      try { body = await resp.json(); } catch (_) { /* partial body optional */ }
      return { data: normalizeTranscript(body), partial: true, error: null };
    }
    if (!resp.ok) return { data: null, partial: false, error: 'Failed to load transcript (' + resp.status + ')' };
    return { data: normalizeTranscript(await resp.json()), partial: false, error: null };
  } catch (err) {
    return { data: null, partial: false, error: 'Failed to load transcript: ' + err.message };
  }
}

if (typeof window !== 'undefined') {
  window._ccTranscriptViewer = {
    DETAIL_TABS, normalizeTranscript, renderToolTrace, renderTranscript, renderErrors,
    renderDetailPanel, fetchAgentTranscript,
  };
}
