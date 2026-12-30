import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { reapNoticeText, formatIdleDuration } from './reap-notice.js';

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
  assert.equal(reapNoticeText({ type: 'system', reaped: true }),
    'Session closed after being idle - your next message will resume it');
});

test('index.html loads reap-notice.js and app.js uses it on the SSE stream', () => {
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  assert.match(html, /<script type="module" src="\/reap-notice\.js"><\/script>/);
  const app = readFileSync(join(dir, 'app.js'), 'utf8');
  assert.match(app, /window\._ccReapNoticeText/);
  assert.match(app, /data\.reaped/);
});
