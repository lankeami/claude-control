/**
 * Transcript viewer — detail panel for one workflow agent's parsed transcript.
 *
 * Consumes GET /api/workflows/{runId}/agents/{agentId}/transcript (ParsedTranscript).
 * Owns the panel structure (tabs, loading, error states) and the three tab
 * bodies. All transcript content is escaped or DOMPurify-sanitized.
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

// ---------------------------------------------------------------------------
// Tab bodies. Every transcript-derived string is HTML-escaped (esc) or passed
// through DOMPurify (markdown) because the bodies are injected with x-html.
// ---------------------------------------------------------------------------

function truncate(s, n) {
  s = String(s == null ? '' : s).replace(/\s+/g, ' ').trim();
  return s.length > n ? s.slice(0, n - 1) + '…' : s;
}

/** One-line summary of a tool input (command, path, pattern...). */
function summarizeInput(input) {
  if (input == null) return '';
  if (typeof input === 'string') return input;
  const key = ['command', 'filePath', 'file_path', 'path', 'pattern', 'url', 'query', 'prompt', 'description']
    .find((k) => typeof input[k] === 'string');
  return key ? input[key] : JSON.stringify(input);
}

function pretty(v) {
  if (v == null) return '';
  if (typeof v === 'string') return v;
  try { return JSON.stringify(v, null, 2); } catch (_) { return String(v); }
}

function fmtDuration(ms) {
  if (typeof ms !== 'number' || !isFinite(ms)) return '';
  return ms >= 1000 ? (ms / 1000).toFixed(1) + 's' : Math.round(ms) + 'ms';
}

function tokenTotal(t) {
  if (!t) return null;
  if (typeof t === 'number') return t;
  const n = (t.input ?? t.input_tokens ?? 0) + (t.output ?? t.output_tokens ?? 0);
  return n || null;
}

function resultIsError(r) {
  return !!(r && (r.isError ?? r.is_error));
}

/** Escaped <pre><code>, syntax-highlighted via highlight.js when loaded (hljs escapes its own output). */
function codeBlock(text, lang) {
  const hl = typeof window !== 'undefined' ? window.hljs : undefined;
  const src = String(text == null ? '' : text);
  if (hl && lang && typeof hl.getLanguage === 'function' && hl.getLanguage(lang) && src.length < 20000) {
    try { return '<pre><code class="hljs">' + hl.highlight(src, { language: lang }).value + '</code></pre>'; } catch (_) { /* fall through */ }
  }
  return '<pre><code>' + esc(src) + '</code></pre>';
}

export function renderToolTrace(toolCalls) {
  const calls = toolCalls || [];
  if (!calls.length) return '<div class="tab-empty">No tool calls</div>';
  const rows = calls.map((c, i) => {
    const err = resultIsError(c.result);
    const tok = tokenTotal(c.tokensUsed ?? c.tokens_used);
    const dur = fmtDuration(c.durationMs ?? c.duration_ms);
    const inputObj = c.input;
    const inputLang = inputObj && typeof inputObj === 'object' ? 'json' : '';
    const resultText = c.result == null ? '' : (typeof c.result === 'object' && 'content' in c.result ? pretty(c.result.content) : pretty(c.result));
    return '<tbody class="tool-row-group">'
      + '<tr class="tool-row' + (err ? ' error' : '') + '" data-tool-toggle="' + i + '" tabindex="0" role="button" aria-expanded="false">'
      + '<td class="tool-name">' + esc(c.tool) + '</td>'
      + '<td class="tool-input">' + esc(truncate(summarizeInput(inputObj), 60)) + '</td>'
      + '<td>' + esc(dur) + '</td>'
      + '<td>' + (tok == null ? '' : esc(tok)) + '</td>'
      + '<td class="tool-status">' + (err ? '✗' : '✓') + '</td>'
      + '</tr>'
      + '<tr class="tool-detail hidden"><td colspan="5">'
      + '<div class="tool-detail-label">Input</div>' + codeBlock(pretty(inputObj), inputLang)
      + '<div class="tool-detail-label">' + (err ? 'Error output' : 'Output') + '</div>'
      + codeBlock(resultText.length > 20000 ? resultText.slice(0, 20000) + '\n… (truncated)' : resultText, '')
      + '</td></tr></tbody>';
  }).join('');
  return '<table class="tool-trace"><thead><tr><th>Tool</th><th>Input</th><th>Duration</th><th>Tokens</th><th>Status</th></tr></thead>'
    + rows + '</table>';
}

/** Minimal markdown for environments without marked/DOMPurify (Node tests). Input is escaped first, so output is safe. */
function fallbackMarkdown(text) {
  const blocks = [];
  let t = esc(text).replace(/```[^\n]*\n([\s\S]*?)```/g, (_, code) => {
    blocks.push('<pre><code>' + code + '</code></pre>');
    return '\u0000' + (blocks.length - 1) + '\u0000';
  });
  t = t.split(/\n{2,}/).map((para) => {
    const h = /^(#{1,6}) (.*)$/.exec(para);
    if (h) return '<h' + h[1].length + '>' + h[2] + '</h' + h[1].length + '>';
    return '<p>' + para.replace(/`([^`\n]+)`/g, '<code>$1</code>').replace(/\n/g, '<br>') + '</p>';
  }).join('');
  return t.replace(/\u0000(\d+)\u0000/g, (_, i) => blocks[+i]).replace(/<p>(<pre>[\s\S]*?<\/pre>)<\/p>/g, '$1');
}

function markdownToSafeHtml(text) {
  const g = typeof window !== 'undefined' ? window : globalThis;
  const md = g.marked;
  const purify = g.DOMPurify;
  if (md && purify && typeof purify.sanitize === 'function') {
    const parse = typeof md.parse === 'function' ? md.parse.bind(md) : md;
    try { return purify.sanitize(parse(String(text == null ? '' : text))); } catch (_) { /* fall through */ }
  }
  return fallbackMarkdown(text);
}

export function renderTranscript(messages) {
  const msgs = messages || [];
  if (!msgs.length) return '<div class="tab-empty">No messages</div>';
  return msgs.map((m) => {
    const content = typeof m.content === 'string' ? m.content : pretty(m.content);
    return '<div class="transcript-message transcript-' + esc(String(m.type || 'unknown').replace(/[^a-z0-9_-]/gi, '')) + '">'
      + '<small>' + esc(m.type || '') + (m.timestamp ? ' · ' + esc(m.timestamp) : '') + (m.model ? ' · ' + esc(m.model) : '') + '</small>'
      + '<div class="transcript-body">' + markdownToSafeHtml(content) + '</div></div>';
  }).join('');
}

/** True when a parse error means the transcript is partial (aborted, read failure, or unfinished tool call). */
function isIncompleteParseError(msg) {
  return /parse aborted|read error|incomplete|truncated/i.test(String(msg == null ? '' : msg));
}

/** Banner warning that the transcript is partial; empty string when nothing indicates that. */
export function renderParseBanner(parseErrors) {
  const n = (parseErrors || []).filter(isIncompleteParseError).length;
  if (!n) return '';
  return '<div class="parse-warning" role="alert" style="color:#f59e0b;font-size:11px;margin-bottom:4px;">'
    + 'Transcript may be incomplete (' + n + ' parse issue' + (n === 1 ? '' : 's') + '). See the Errors tab for details.</div>';
}

export function renderErrors(errors, parseErrors) {
  const errs = errors || [];
  const perrs = parseErrors || [];
  if (!errs.length && !perrs.length) return '<div class="tab-empty">No errors</div>';
  const toolHtml = errs.length ? '<div class="errors-list">' + errs.map((e) =>
    '<div class="error-item"><strong>' + esc(e.tool) + '</strong>: ' + esc(e.message)
    + (e.output ? '<pre>' + esc(e.output) + '</pre>' : '') + '</div>').join('') + '</div>' : '';
  const parseHtml = perrs.length ? '<div class="parse-errors-list"><div class="tool-detail-label">Parse errors ('
    + perrs.length + ')</div><ul>' + perrs.map((m) => '<li>' + esc(m) + '</li>').join('') + '</ul></div>' : '';
  return toolHtml + parseHtml;
}

// Row expand/collapse for the tool trace. Delegated because bodies are x-html
// (no Alpine directives inside). Registered once, browser only.
function toggleToolRow(row) {
  const detail = row.nextElementSibling;
  if (!detail || !detail.classList.contains('tool-detail')) return;
  const open = detail.classList.toggle('hidden') === false;
  row.setAttribute('aria-expanded', open ? 'true' : 'false');
}

/** Full panel HTML (string form; the live UI renders the same pieces via Alpine). */
export function renderDetailPanel(transcript, activeTab) {
  const t = normalizeTranscript(transcript);
  const active = DETAIL_TABS.some((x) => x.id === activeTab) ? activeTab : DETAIL_TABS[0].id;
  const bodies = {
    'tool-trace': renderToolTrace(t.toolCalls),
    'full-transcript': renderTranscript(t.messages),
    'errors-tab': renderErrors(t.errors, t.parseErrors),
  };
  const counts = { 'tool-trace': t.toolCalls.length, 'full-transcript': t.messages.length, 'errors-tab': t.errors.length + t.parseErrors.length };
  const warn = renderParseBanner(t.parseErrors);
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

if (typeof document !== 'undefined') {
  document.addEventListener('click', (e) => {
    const row = e.target && e.target.closest && e.target.closest('tr[data-tool-toggle]');
    if (row) toggleToolRow(row);
  });
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    const row = e.target && e.target.closest && e.target.closest('tr[data-tool-toggle]');
    if (row) { e.preventDefault(); toggleToolRow(row); }
  });
}

if (typeof window !== 'undefined') {
  window._ccTranscriptViewer = {
    DETAIL_TABS, normalizeTranscript, renderToolTrace, renderTranscript, renderErrors,
    renderParseBanner, renderDetailPanel, fetchAgentTranscript,
  };
}
