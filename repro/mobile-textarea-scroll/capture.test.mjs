// Issue #391: the Playwright capture reproduced the phone/tablet scroll loop
// (step 1); it now guards the fix and the clean desktop baseline.
//
// Run: node --test repro/mobile-textarea-scroll/capture.test.mjs
// Needs Go (builds the server) and Playwright (PLAYWRIGHT_MODULE, a global
// install, or the npx cache). Skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { runAll, summarize, loadPlaywright } from './capture.mjs';

let results = null;
let mainResults = null;
let skip = false;

before(async () => {
  if (!(await loadPlaywright())) { skip = true; return; }
  results = await runAll({ write: true });
  // Same capture against the app as it was on main (after #389, before the
  // #391 fix): the phone profile must reproduce the regression.
  mainResults = await runAll({ ref: 'main', profiles: ['phone-keyboard'] });
}, { timeout: 360000 });

const get = (name) => results.find((r) => r.profile === name);

// Before the #391 fix every keyboard profile looped (app.js called scrollTo
// once per keystroke and the visual viewport flipped ~39 times). After the
// fix app.js must leave Safari's caret-reveal pan alone in all three layouts.
for (const profile of ['phone-keyboard', 'tablet-portrait-keyboard', 'tablet-landscape-keyboard']) {
  test(`${profile}: typing no longer triggers the scroll loop`, (t) => {
    if (skip) return t.skip('playwright not available');
    const s = summarize(get(profile));
    assert.ok(s.focusedTextarea, 'textarea must be focused during the capture');
    assert.ok(s.focusedAtEnd, 'textarea must keep focus while typing');
    assert.equal(s.appScrollToDuringTyping, 0,
      `app.js must not call scrollTo while typing, got ${s.appScrollToDuringTyping}`);
    assert.ok(s.panFlipsDuringTyping < 3,
      `visual viewport must not flip between panned and unpanned, got ${s.panFlipsDuringTyping}`);
    assert.equal(s.loopDetected, false);
  });
}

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

test('every capture samples scrollTop and activeElement while typing', (t) => {
  if (skip) return t.skip('playwright not available');
  for (const r of results) {
    const s = summarize(r);
    assert.ok(s.samplesDuringTyping >= 20,
      `${r.profile}: expected >= 20 samples while typing, got ${s.samplesDuringTyping}`);
    const sample = r.log.find((e) => e.type === 'sample');
    assert.equal(typeof sample.scrollTop, 'number');
    assert.ok('activeElement' in sample, `${r.profile}: sample lacks activeElement`);
  }
});

test('after the fix, no profile oscillates or loses focus in the samples', (t) => {
  if (skip) return t.skip('playwright not available');
  for (const r of results) {
    const s = summarize(r);
    assert.ok(s.sampleOscillations < 3, `${r.profile}: ${s.sampleOscillations} oscillations`);
    assert.equal(s.focusLostSamples, 0, `${r.profile}: focus lost in ${s.focusLostSamples} samples`);
  }
});

test('main (pre-fix) reproduces the phone oscillation', (t) => {
  if (skip) return t.skip('playwright not available');
  assert.equal(mainResults.length, 1);
  const s = summarize(mainResults[0]);
  assert.equal(s.profile, 'phone-keyboard');
  assert.ok(s.samplesDuringTyping >= 20);
  assert.ok(s.sampleOscillations >= 3,
    `expected scroll position to oscillate on main, got ${s.sampleOscillations} flips`);
  assert.equal(s.loopDetected, true);
});
