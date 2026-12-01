import { test } from 'node:test';
import assert from 'node:assert/strict';
import { renderDetailPanel, normalizeTranscript, fetchAgentTranscript } from './transcript-viewer.js';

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
