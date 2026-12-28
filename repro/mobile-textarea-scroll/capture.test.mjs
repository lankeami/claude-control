// Issue #391 step 1: the Playwright capture must reproduce the phone scroll
// loop and record clean baselines for desktop and tablet.
//
// Run: node --test repro/mobile-textarea-scroll/capture.test.mjs
// Needs Go (builds the server) and Playwright (PLAYWRIGHT_MODULE, a global
// install, or the npx cache). Skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { runAll, summarize, loadPlaywright } from './capture.mjs';

let results = null;
let skip = false;

before(async () => {
  if (!(await loadPlaywright())) { skip = true; return; }
  results = await runAll({ write: true });
}, { timeout: 240000 });

const get = (name) => results.find((r) => r.profile === name);

test('phone + keyboard model: capture shows the scroll loop while typing', (t) => {
  if (skip) return t.skip('playwright not available');
  const s = summarize(get('phone-keyboard'));
  assert.ok(s.focusedTextarea, 'textarea must be focused during the capture');
  // Each loop iteration: Safari pans (vv scroll) -> app.js scrollTo(0,0) ->
  // pan reset -> next keystroke re-pans.
  assert.ok(s.appScrollToDuringTyping >= 3,
    `expected app.js to call scrollTo repeatedly while typing, got ${s.appScrollToDuringTyping}`);
  assert.ok(s.panFlipsDuringTyping >= 3,
    `expected the visual viewport to flip between panned and unpanned, got ${s.panFlipsDuringTyping}`);
  assert.equal(s.loopDetected, true);
});

test('desktop baseline: typing triggers no programmatic scroll', (t) => {
  if (skip) return t.skip('playwright not available');
  const s = summarize(get('desktop'));
  assert.ok(s.focusedTextarea);
  assert.equal(s.appScrollToDuringTyping, 0);
  assert.equal(s.loopDetected, false);
});

test('every viewport profile produced a capture with the event log', (t) => {
  if (skip) return t.skip('playwright not available');
  const names = results.map((r) => r.profile).sort();
  assert.deepEqual(names, [
    'desktop', 'phone', 'phone-keyboard',
    'tablet-landscape', 'tablet-landscape-keyboard',
    'tablet-portrait', 'tablet-portrait-keyboard',
  ]);
  for (const r of results) {
    assert.ok(Array.isArray(r.log) && r.log.length > 0, `${r.profile} log is empty`);
    assert.ok(r.log.some((e) => e.type === 'focus'), `${r.profile} never focused the textarea`);
  }
});
