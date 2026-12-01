/**
 * Workflow run card — state helpers for `workflow_run` SSE events.
 *
 * A managed session that invokes Claude Code's built-in Workflow tool (e.g.
 * the autoship pipeline) does its real work in background subagents. The
 * server watches the run's sidecar journal and pushes full-run snapshots on
 * the per-session SSE stream; these helpers reduce those snapshots into the
 * state the live run card renders.
 *
 * Dual-mode: ESM export for tests/Node.js, browser global for app.js.
 */

/** Upsert a workflow_run snapshot into the runs list, keyed by run_id. */
export function upsertWorkflowRun(runs, snapshot) {
  if (!snapshot || !snapshot.run_id) return runs || [];
  snapshot._lastUpdated = Date.now();
  const next = (runs || []).slice();
  const i = next.findIndex((r) => r.run_id === snapshot.run_id);
  if (i >= 0) {
    if (!snapshot._sessionId && next[i]._sessionId) {
      snapshot._sessionId = next[i]._sessionId;
      snapshot._sessionName = next[i]._sessionName;
    }
    next[i] = snapshot;
  } else {
    next.push(snapshot);
  }
  return next;
}

/**
 * Mark tool workflow runs from a specific session as completed or stale when
 * the session's SSE stream closes. If all agents are complete the run is
 * "completed"; otherwise it becomes "stale".
 */
export function markSessionRunsTerminal(runs, sessionId) {
  if (!runs || !sessionId) return runs || [];
  let changed = false;
  const next = runs.map((r) => {
    if (r._sessionId !== sessionId || (r.status !== 'running')) return r;
    const allComplete = r.agents && r.agents.length > 0 &&
      r.agents.every((a) => a.status === 'complete');
    changed = true;
    return { ...r, status: allComplete ? 'completed' : 'stale' };
  });
  return changed ? next : runs;
}

/**
 * Flatten an agent's structured result into [{key, value, isUrl}] entries.
 * Only scalar values render; http(s) URLs are flagged for link rendering.
 */
export function workflowRunResultLinks(result) {
  if (!result || typeof result !== 'object') return [];
  const entries = [];
  for (const [key, raw] of Object.entries(result)) {
    if (raw === null || typeof raw === 'object') continue;
    const value = String(raw);
    const isUrl = /^https?:\/\//i.test(value);
    entries.push({ key, value, isUrl });
  }
  return entries;
}

/** Humanize a token count: 15200 -> "15.2K", 46298 -> "46.3K", 1500000 -> "1.5M". */
export function humanizeTokens(n) {
  n = Number(n) || 0;
  if (n < 1000) return String(n);
  if (n < 1000000) return (Math.round(n / 100) / 10).toFixed(1) + 'K';
  return (Math.round(n / 100000) / 10).toFixed(1) + 'M';
}

/** Format milliseconds: 144392 -> "2m 24s", 45000 -> "45s", 3725000 -> "1h 2m". */
export function formatTiming(ms) {
  const total = Math.round((Number(ms) || 0) / 1000);
  if (total <= 0) return '';
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return h + 'h ' + m + 'm';
  if (m > 0) return m + 'm ' + s + 's';
  return s + 's';
}

/**
 * Normalize the agent's token_count (Go emits snake_case keys: input, output,
 * cache_write, cache_read; camelCase accepted too) into {input,output,cacheWrite,cacheRead}.
 */
export function agentTokens(agent) {
  const t = (agent && (agent.token_count || agent.tokenCount)) || null;
  if (!t) return null;
  const pick = (a, b) => Number(t[a] !== undefined ? t[a] : t[b]) || 0;
  return {
    input: pick('input', 'input'),
    output: pick('output', 'output'),
    cacheWrite: pick('cache_write', 'cacheWrite'),
    cacheRead: pick('cache_read', 'cacheRead'),
  };
}

/** The Interrupt button is enabled only for running or stale agents. */
export function canInterruptAgent(agent) {
  return !!agent && (agent.status === 'running' || agent.status === 'stale');
}

/** Card summary: tool badges, humanized tokens, formatted timing (always computed). */
export function agentCardSummary(agent) {
  const tokens = agentTokens(agent);
  const timingMs = (agent && (agent.timing_ms !== undefined ? agent.timing_ms : agent.timingMs)) || 0;
  const tools = (agent && (agent.tools_used || agent.toolsUsed)) || [];
  return {
    tools: Array.isArray(tools) ? tools : [],
    tokens: tokens && {
      input: humanizeTokens(tokens.input),
      output: humanizeTokens(tokens.output),
      cacheWrite: humanizeTokens(tokens.cacheWrite),
      cacheRead: humanizeTokens(tokens.cacheRead),
    },
    timing: formatTiming(timingMs),
    canInterrupt: canInterruptAgent(agent),
  };
}

/** One-line inline status from an InterruptResponse (shown for ~3s). */
export function interruptStatusText(res) {
  if (!res) return 'Interrupted';
  const st = res.statusResponse;
  if (!res.responded || !st) return 'Interrupt sent (no activity yet)';
  const last = st.lastToolName ? st.lastToolName : st.lastKnownStatus;
  return 'Interrupted: ' + (last || 'idle');
}

const esc = (v) => String(v).replace(/[&<>"']/g, (c) =>
  ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

/** HTML-string rendering of the card summary (used by tests / non-Alpine callers). */
export function renderAgentCard(agent) {
  const sum = agentCardSummary(agent);
  const badges = sum.tools.map((t) => '<span class="tool-badge">' + esc(t) + '</span>').join('');
  const tok = sum.tokens
    ? '<span class="token-summary">' + sum.tokens.input + ' in / ' + sum.tokens.output + ' out</span>'
    : '';
  const time = sum.timing ? '<span class="agent-timing">' + esc(sum.timing) + '</span>' : '';
  const btn = '<button class="interrupt-btn"' + (sum.canInterrupt ? '' : ' disabled') + '>Interrupt</button>';
  return '<div class="agent-card-summary">' + badges + tok + time + btn + '</div>';
}

if (typeof window !== 'undefined') {
  window._ccUpsertWorkflowRun = upsertWorkflowRun;
  window._ccWorkflowRunResultLinks = workflowRunResultLinks;
  window._ccMarkSessionRunsTerminal = markSessionRunsTerminal;
  window._ccAgentCardSummary = agentCardSummary;
  window._ccInterruptStatusText = interruptStatusText;
}
