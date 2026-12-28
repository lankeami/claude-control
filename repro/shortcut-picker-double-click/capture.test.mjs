// Issue #399: desktop shortcut picker. One click on a send-mode tile must send
// the prompt and close the picker, and the picker must show every tile
// without an inner scrollbar (the scrollbar reflows the grid and moves the
// tiles under the pointer).
//
// Run: node --test repro/shortcut-picker-double-click/capture.test.mjs
// Needs Go (builds the server) and Playwright (PLAYWRIGHT_MODULE, a global
// install, or the npx cache). Skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { capture, summarize, SHORTCUTS } from './capture.mjs';
import { loadPlaywright } from '../mobile-textarea-scroll/capture.mjs';

let c = null;
let s = null;
let edge = null;
let skip = false;

before(async () => {
  if (!(await loadPlaywright())) { skip = true; return; }
  c = await capture({ engine: 'chromium', classicScrollbars: true });
  s = summarize(c);
  // A realistic press held past the 0.1s :active transition, near the tile's edge.
  edge = await capture({ engine: 'chromium', classicScrollbars: true, clickAt: 'edge', pressMs: 250 });
}, { timeout: 300000 });

test('capture recorded the click sequence on the tile', (t) => {
  if (skip) return t.skip('playwright not available');
  assert.deepEqual(c.pageErrors, []);
  assert.equal(c.openState.tiles, SHORTCUTS.length);
  assert.equal(s.mousedownTarget, 'tile:0');
});

test('popup does not move between mousedown and mouseup', (t) => {
  if (skip) return t.skip('playwright not available');
  assert.equal(s.popupMovedBetweenDownAndUp, false, `rect at mousedown ${JSON.stringify(s.rectAtMousedown)} vs mouseup ${JSON.stringify(s.rectAtMouseup)}`);
  assert.equal(s.mouseupTarget, 'tile:0');
  assert.equal(s.clickTarget, 'tile:0');
});

test('one click on a send-mode tile sends the prompt and closes the picker', (t) => {
  if (skip) return t.skip('playwright not available');
  assert.deepEqual(c.sent, [c.clickedTile.value]);
  assert.equal(s.pickerClosed, true);
});

test('picker shows every tile without scrolling at 1280x800', (t) => {
  if (skip) return t.skip('playwright not available');
  const o = c.openState;
  assert.equal(o.scrolls, false, `popup scrolls: scrollHeight ${o.scrollHeight} > clientHeight ${o.clientHeight} (${o.tiles} tiles in ${o.columns} columns)`);
});

// Root cause of the two-click report: the desktop `.shortcut-picker-item:active`
// rule shrank the pressed tile (transform: scale(0.95)). Between mousedown and
// mouseup the tile moved out from under a pointer near its edge, so mouseup
// hit the popup, the click was retargeted to the popup, and nothing was sent.
test('pressed tile keeps its geometry on a fine pointer (no :active shrink)', (t) => {
  if (skip) return t.skip('playwright not available');
  assert.equal(edge.pressedTransform, 'none', `pressed tile transform ${edge.pressedTransform}`);
  assert.equal(edge.underPointerBeforeMouseup, 'tile:0');
});

test('one click near the tile edge sends the prompt', (t) => {
  if (skip) return t.skip('playwright not available');
  const e = summarize(edge);
  assert.equal(e.clickTarget, 'tile:0', `click target ${e.clickTarget}`);
  assert.deepEqual(edge.sent, [edge.clickedTile.value]);
  assert.equal(e.pickerClosed, true);
});
