// Issue #391: the Playwright capture reproduced the phone/tablet scroll loop
// (step 1); it now guards the fix and the clean desktop baseline.
//
// Run: node --test repro/mobile-textarea-scroll/capture.test.mjs
// Needs Go (builds the server) and Playwright (PLAYWRIGHT_MODULE, a global
// install, or the npx cache). Skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, statSync } from 'node:fs';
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

// Step 7 (#391): final verification on the fixed build. For every viewport
// the visible position may change direction at most once while typing, the
// textarea must stay document.activeElement, it must stay inside the visible
// part of the viewport (above the emulated keyboard), and a screenshot with
// the textarea focused must be written for review.
test('summarize counts direction changes and hidden-textarea samples', () => {
  const s = (scrollTop, vvOffsetTop, taTop, taBottom, vvHeight = 500) =>
    ({ type: 'sample', scrollTop, vvOffsetTop, vvHeight, taTop, taBottom, activeElement: 'promptInput' });
  const log = [
    { type: 'mark:typing-start' },
    s(0, 0, 400, 450), s(0, 100, 400, 450), s(0, 100, 400, 450), s(0, 0, 400, 450),
    s(0, 100, 400, 450), s(0, 100, 700, 750),
    { type: 'mark:typing-end' },
  ];
  const r = summarize({ profile: 'unit', focusedAtEnd: 'promptInput', log });
  // 0 -> 100 (down), 100 -> 0 (up: change 1), 0 -> 100 (down: change 2)
  assert.equal(r.directionChanges, 2);
  // last sample: textarea at 700..750 but visible region is 100..600
  assert.equal(r.textareaHiddenSamples, 1);
});

for (const profile of ['desktop', 'phone-keyboard', 'tablet-portrait-keyboard', 'tablet-landscape-keyboard']) {
  test(`${profile}: fixed build is stable, focused and visible while typing`, (t) => {
    if (skip) return t.skip('playwright not available');
    const r = get(profile);
    const s = summarize(r);
    assert.ok(s.directionChanges <= 1, `${profile}: ${s.directionChanges} scroll direction changes`);
    assert.equal(s.focusLostSamples, 0, `${profile}: textarea lost focus in ${s.focusLostSamples} samples`);
    assert.ok(s.focusedAtEnd, `${profile}: textarea is not document.activeElement at the end`);
    assert.ok(s.samplesDuringTyping >= 20);
    assert.equal(s.textareaHiddenSamples, 0, `${profile}: textarea out of view in ${s.textareaHiddenSamples} samples`);
    assert.ok(r.screenshot && existsSync(r.screenshot), `${profile}: no focused-textarea screenshot`);
    assert.ok(statSync(r.screenshot).size > 1000, `${profile}: screenshot is empty`);
  });
}
