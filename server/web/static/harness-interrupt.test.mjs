import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  harnessCauseLabel,
  harnessInterruptNoticeText,
  harnessInterruptFromEvent,
  harnessInterruptFromHistory,
} from './harness-interrupt.js';

const dir = dirname(fileURLToPath(import.meta.url));

test('labels every known harness cause and maps anything else to unknown cause', () => {
  assert.equal(harnessCauseLabel('turn_limit'), 'turn limit reached');
  assert.equal(harnessCauseLabel('stop_button'), 'stop button');
  assert.equal(harnessCauseLabel('permission_timeout'), 'permission request timed out');
  assert.equal(harnessCauseLabel('workflow_cancel'), 'workflow cancelled');
  assert.equal(harnessCauseLabel('workflow_timeout'), 'workflow step timed out');
  assert.equal(harnessCauseLabel('something_new'), 'unknown cause');
  assert.equal(harnessCauseLabel('<img src=x onerror=alert(1)>'), 'unknown cause');
  assert.equal(harnessCauseLabel('__proto__'), 'unknown cause');
  assert.equal(harnessCauseLabel(''), 'unknown cause');
  assert.equal(harnessCauseLabel(undefined), 'unknown cause');
});

test('notice text names the controller and the cause', () => {
  assert.equal(harnessInterruptNoticeText('turn_limit'), 'Interrupted by controller: turn limit reached');
});

test('a permission timeout reads as a denial, not an interrupt (no ESC was sent)', () => {
  assert.equal(harnessInterruptNoticeText('permission_timeout'), 'Denied by controller: permission request timed out');
});

test('builds a distinct harness_interrupt chat message from the SSE event', () => {
  const msg = harnessInterruptFromEvent(
    { type: 'harness_interrupt', cause: 'turn_limit', message: 'Interrupted by the claude-controller harness (turn_limit): x' },
    '2026-12-29T00:00:00.000Z');
  assert.deepEqual(msg, {
    role: 'harness_interrupt',
    cause: 'turn_limit',
    content: 'Interrupted by controller: turn limit reached',
    detail: 'Interrupted by the claude-controller harness (turn_limit): x',
    msg_type: 'text',
    timestamp: '2026-12-29T00:00:00.000Z',
  });
});

test('non-harness events are ignored (user rejections stay user messages)', () => {
  assert.equal(harnessInterruptFromEvent({ type: 'system', reaped: true }), null);
  assert.equal(harnessInterruptFromEvent({ type: 'user', message: { content: 'The user does not want to proceed' } }), null);
  assert.equal(harnessInterruptFromEvent(null), null);
});

test('rebuilds the notice from a persisted harness_interrupt row', () => {
  const msg = harnessInterruptFromHistory({
    role: 'harness_interrupt',
    content: 'Interrupted by the claude-controller harness (permission_timeout): a relayed permission request timed out with no answer',
    created_at: '2026-12-29T01:00:00Z',
  });
  assert.equal(msg.role, 'harness_interrupt');
  assert.equal(msg.cause, 'permission_timeout');
  assert.equal(msg.content, 'Denied by controller: permission request timed out');
  assert.equal(msg.timestamp, '2026-12-29T01:00:00Z');
  assert.equal(harnessInterruptFromHistory({ role: 'user', content: 'hi' }), null);
  assert.equal(harnessInterruptFromHistory({ role: 'harness_interrupt', content: 'garbled' }).content,
    'Interrupted by controller: unknown cause');
});

test('reads the cause from a structured JSON harness_interrupt row', () => {
  const content = JSON.stringify({ cause: 'stop_button', message: 'Interrupted by the claude-controller harness: reworded prose' });
  const msg = harnessInterruptFromHistory({ role: 'harness_interrupt', content, created_at: '2026-12-29T02:00:00Z' });
  assert.equal(msg.cause, 'stop_button');
  assert.equal(msg.content, 'Interrupted by controller: stop button');
  assert.equal(msg.detail, 'Interrupted by the claude-controller harness: reworded prose');
});

test('index.html loads the module and renders a distinct notice; app.js wires SSE and history', () => {
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  assert.match(html, /<script type="module" src="\/harness-interrupt\.js"><\/script>/);
  assert.match(html, /x-if="msg\.role === 'harness_interrupt'"/);
  assert.match(html, /harness-interrupt-msg/);
  const app = readFileSync(join(dir, 'app.js'), 'utf8');
  assert.match(app, /data\.type === 'harness_interrupt'/);
  assert.match(app, /window\._ccHarnessInterruptFromEvent/);
  assert.match(app, /window\._ccHarnessInterruptFromHistory/);
  assert.match(app, /m\.role === 'harness_interrupt'/);
  const css = readFileSync(join(dir, 'style.css'), 'utf8');
  assert.match(css, /\.harness-interrupt-msg/);
});

test('catch-all chat bubble excludes every role that has its own template', () => {
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  const dedicated = [...new Set([...html.matchAll(/x-if="msg\.role === '([a-z_]+)'/g)].map(m => m[1]))];
  assert.ok(dedicated.includes('harness_interrupt'), 'harness_interrupt must have its own template');
  const catchAll = html.match(/x-if="(!msg\.isAutoContinue[^"]*)"/);
  assert.ok(catchAll, 'catch-all chat bubble template not found');
  for (const role of dedicated) {
    assert.ok(catchAll[1].includes(`msg.role !== '${role}'`),
      `catch-all bubble does not exclude '${role}', so it would render twice`);
  }
});

test('app.js history filter keeps harness_interrupt rows in its own clause', () => {
  const app = readFileSync(join(dir, 'app.js'), 'utf8');
  const filter = app.match(/\.filter\(m => (m\.role === 'user'[^\n]*)\)\s*$/m);
  assert.ok(filter, 'history filter not found');
  assert.match(filter[1], /\|\| m\.role === 'harness_interrupt' \|\|/);
});
