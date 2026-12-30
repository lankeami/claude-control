import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { reapNoticeText, formatIdleDuration, applyReapEvent } from './reap-notice.js';

const dir = dirname(fileURLToPath(import.meta.url));

test('formats idle seconds as a compact duration', () => {
  assert.equal(formatIdleDuration(45), '45s');
  assert.equal(formatIdleDuration(1824), '30m 24s');
  assert.equal(formatIdleDuration(1800), '30m');
  assert.equal(formatIdleDuration(3 * 3600 + 120), '3h 2m');
});

test('builds the reap notice for a reap event', () => {
  const text = reapNoticeText({ type: 'system', reaped: true, idle_seconds: 1824 });
  assert.equal(text, 'Session closed after 30m 24s idle - your next message will resume it');
});

test('live notice matches the persisted reap row (server reapNoticeText)', () => {
  // Same inputs and strings as TestReapNoticeTextMatchesLiveNotice in reaper_test.go.
  const cases = [
    [1824, 'Session closed after 30m 24s idle - your next message will resume it (session s1)'],
    [1800, 'Session closed after 30m idle - your next message will resume it (session s1)'],
    [3 * 3600 + 125, 'Session closed after 3h 2m idle - your next message will resume it (session s1)'],
    [45, 'Session closed after 45s idle - your next message will resume it (session s1)'],
    [0, 'Session closed after being idle - your next message will resume it (session s1)'],
  ];
  for (const [secs, want] of cases) {
    assert.equal(reapNoticeText({ type: 'system', reaped: true, session_id: 's1', idle_seconds: secs }), want);
  }
});

test('non-reap system events produce no notice (unknown fields are no-ops)', () => {
  assert.equal(reapNoticeText({ type: 'system', subtype: 'init', model: 'x' }), null);
  assert.equal(reapNoticeText({ type: 'system', reaped: false }), null);
  assert.equal(reapNoticeText({ type: 'system', something_new: 1 }), null);
  assert.equal(reapNoticeText({ type: 'assistant', reaped: true }), null);
  assert.equal(reapNoticeText(null), null);
});

test('missing or bad idle_seconds still yields a notice', () => {
  const want = 'Session closed after being idle - your next message will resume it';
  assert.equal(reapNoticeText({ type: 'system', reaped: true }), want);
  for (const bad of [0, -5, 'abc', NaN, null, Infinity]) {
    assert.equal(reapNoticeText({ type: 'system', reaped: true, idle_seconds: bad }), want,
      `idle_seconds=${String(bad)}`);
  }
});

test('applyReapEvent marks the reaped session idle and returns the chat message', () => {
  const sessions = [{ id: 'a', activity_state: 'working' }, { id: 'b', activity_state: 'waiting' }];
  const msg = applyReapEvent(sessions, 'b',
    { type: 'system', reaped: true, session_id: 'a', idle_seconds: 1824 }, '2026-12-29T00:00:00.000Z');
  assert.deepEqual(msg, {
    role: 'system',
    content: 'Session closed after 30m 24s idle - your next message will resume it (session a)',
    msg_type: 'text',
    timestamp: '2026-12-29T00:00:00.000Z',
  });
  assert.equal(sessions[0].activity_state, 'idle');
  assert.equal(sessions[1].activity_state, 'waiting', 'other sessions untouched');
});

test('applyReapEvent falls back to the selected session when session_id is missing', () => {
  const sessions = [{ id: 'a', activity_state: 'working' }, { id: 'b', activity_state: 'working' }];
  const msg = applyReapEvent(sessions, 'b', { type: 'system', reaped: true, idle_seconds: 60 });
  assert.equal(msg.content, 'Session closed after 1m idle - your next message will resume it');
  assert.equal(typeof msg.timestamp, 'string');
  assert.equal(sessions[0].activity_state, 'working');
  assert.equal(sessions[1].activity_state, 'idle');
});

test('applyReapEvent is a no-op for non-reap events and tolerates missing sessions', () => {
  const sessions = [{ id: 'a', activity_state: 'working' }];
  assert.equal(applyReapEvent(sessions, 'a', { type: 'system', subtype: 'init' }), null);
  assert.equal(sessions[0].activity_state, 'working');
  const msg = applyReapEvent(null, 'a', { type: 'system', reaped: true, session_id: 'zzz' });
  assert.equal(msg.role, 'system');
});

test('index.html loads reap-notice.js and app.js uses it on the SSE stream', () => {
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  assert.match(html, /<script type="module" src="\/reap-notice\.js"><\/script>/);
  const app = readFileSync(join(dir, 'app.js'), 'utf8');
  assert.match(app, /window\._ccApplyReapEvent/);
  assert.match(app, /data\.reaped/);
});
