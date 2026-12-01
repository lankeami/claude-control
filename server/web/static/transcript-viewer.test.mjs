import { test } from 'node:test';
import assert from 'node:assert/strict';
import { renderDetailPanel, normalizeTranscript, fetchAgentTranscript, renderToolTrace, renderTranscript, renderErrors, renderParseBanner } from './transcript-viewer.js';

const sample = {
  tool_calls: [{ tool: 'Bash', input: { command: 'ls -la' }, result: { content: 'x', is_error: false }, duration_ms: 150 }],
  messages: [{ type: 'assistant', content: '# hi', timestamp: '2026-11-24T00:00:00Z' }],
  errors: [{ tool: 'Bash', message: 'exit code 1' }],
  parse_errors: [],
};

test('renderDetailPanel includes all three tabs', () => {
  const html = renderDetailPanel(sample);
  for (const id of ['tool-trace', 'full-transcript', 'errors-tab']) assert.ok(html.includes(id), id);
  assert.ok(html.includes('Tool Trace (1)'));
});

test('first tab active, others hidden by default; activeTab honored', () => {
  assert.ok(renderDetailPanel(sample).includes('<div id="full-transcript" class="tab-content hidden">'));
  assert.ok(renderDetailPanel(sample, 'errors-tab').includes('<div id="errors-tab" class="tab-content">'));
});

test('normalizeTranscript accepts snake and camel case and null', () => {
  assert.equal(normalizeTranscript(sample).toolCalls[0].durationMs, 150);
  assert.equal(normalizeTranscript({ toolCalls: [{ tool: 'X' }] }).toolCalls.length, 1);
  assert.deepEqual(normalizeTranscript(null).errors, []);
});

test('empty transcript renders empty states', () => {
  assert.ok(renderDetailPanel({}).includes('No tool calls'));
});

test('fetch: 404 -> null data, no error', async () => {
  const r = await fetchAgentTranscript(async () => ({ status: 404, ok: false }), 'k', 'r', 'a');
  assert.deepEqual(r, { data: null, partial: false, error: null });
});

test('fetch: 408 -> partial data', async () => {
  const r = await fetchAgentTranscript(async () => ({ status: 408, ok: false, json: async () => sample }), 'k', 'r', 'a');
  assert.equal(r.partial, true);
  assert.equal(r.data.toolCalls.length, 1);
});

test('fetch: 500 and network error -> error message', async () => {
  const a = await fetchAgentTranscript(async () => ({ status: 500, ok: false }), 'k', 'r', 'a');
  assert.match(a.error, /500/);
  const b = await fetchAgentTranscript(async () => { throw new Error('boom'); }, 'k', 'r', 'a');
  assert.match(b.error, /boom/);
});

test('fetch: 200 -> normalized data and encoded url', async () => {
  let seen;
  const r = await fetchAgentTranscript(async (u) => { seen = u; return { status: 200, ok: true, json: async () => sample }; }, 'k', 'r/1', 'a');
  assert.equal(r.data.messages.length, 1);
  assert.ok(seen.includes('r%2F1'));
});

test('renderToolTrace: table with tool, truncated input, duration, tokens, status', () => {
  const html = renderToolTrace([
    { tool: 'Bash', input: { command: "find /path -name '*.js'" }, result: { content: 'a.js', isError: false }, durationMs: 245, tokensUsed: { input: 100, output: 50 } },
    { tool: 'Read', input: { filePath: '/path/file1.js' }, result: { content: 'x', is_error: true }, durationMs: 120, tokensUsed: { input: 50, output: 200 } },
  ]);
  for (const s of ['Bash', 'find /path', '245ms', '150', 'Read', '120ms', '250', 'tool-trace']) assert.ok(html.includes(s), s);
  assert.equal((html.match(/class="tool-row error"/g) || []).length, 1);
  assert.ok(html.includes('\u2717') && html.includes('\u2713'));
});

test('renderToolTrace: long input truncated in row, escaped everywhere', () => {
  const html = renderToolTrace([{ tool: '<b>x</b>', input: { command: '<script>alert(1)</script>' + 'a'.repeat(200) }, result: { content: '<img src=x onerror=alert(1)>' } }]);
  assert.ok(!html.includes('<script>') && !html.includes('<img') && !html.includes('<b>x'));
  assert.ok(html.includes('\u2026'));
});

test('renderTranscript: markdown rendered, raw HTML escaped in fallback', () => {
  const html = renderTranscript([{ type: 'assistant', content: '# Running command\n\n```bash\necho test\n```\n\nOutput: test <script>x</script>', timestamp: '2026-11-24T03:49:51Z' }]);
  assert.ok(html.includes('<h1>') && html.includes('<code>') && html.includes('2026-11-24T03:49:51Z'));
  assert.ok(!html.includes('<script>'));
});

test('renderErrors: escapes and handles empty', () => {
  assert.ok(renderErrors([]).includes('No errors'));
  const html = renderErrors([{ tool: 'Bash', message: 'exit <1>', output: '<b>boom</b>' }]);
  assert.ok(html.includes('error-item') && html.includes('exit &lt;1&gt;') && !html.includes('<b>boom'));
});

test('renderErrors: lists parse errors escaped', () => {
  const html = renderErrors([], ['line 42: <bad> JSON']);
  assert.ok(html.includes('Parse errors (1)'));
  assert.ok(html.includes('line 42: &lt;bad&gt; JSON'));
  assert.ok(!html.includes('No errors'));
});

test('renderParseBanner: only for aborted/incomplete errors', () => {
  assert.equal(renderParseBanner([]), '');
  assert.equal(renderParseBanner(['line 3: exceeds max length, skipped']), '');
  assert.ok(renderParseBanner(['parse aborted after line 9: x']).includes('may be incomplete'));
  assert.ok(renderParseBanner(['tool_use t1 (Bash) has no result (incomplete transcript)']).includes('1 parse issue'));
});

test('renderDetailPanel: banner and error count include parse errors', () => {
  const html = renderDetailPanel({ parse_errors: ['parse aborted after line 5: eof'] }, 'errors-tab');
  assert.ok(html.includes('parse-warning'));
  assert.ok(html.includes('Errors (1)'));
  assert.ok(html.includes('parse aborted after line 5'));
});
