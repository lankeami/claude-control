// Issue #399: at 1280x800 the desktop shortcut picker must show a typical
// set of ~30 shortcuts without an inner scrollbar. Before the grid was
// enlarged (popup capped at 400x320px) the picker scrolled; this check is red
// against that CSS. It uses 32 tiles: at exactly 30 the old CSS is bistable
// (6 columns at 272px with no scrollbar, or 5 columns with a classic
// scrollbar as in the reported screenshot) and headless Chromium settles on
// the 6-column layout, while 32 tiles overflow deterministically
// (scrollHeight 324 > clientHeight 318).
//
// Run: node --test repro/shortcut-picker-double-click/no-scroll.test.mjs
// Against the pre-fix CSS:
//   SHORTCUT_PICKER_REF=772c204^ node --test repro/shortcut-picker-double-click/no-scroll.test.mjs
// Needs Go and Playwright; skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { capture, SHORTCUTS, VIEWPORT } from './capture.mjs';
import { loadPlaywright } from '../mobile-textarea-scroll/capture.mjs';

const COUNT = 32;
const SET = SHORTCUTS.slice(0, COUNT);

let c = null;
let skip = false;

before(async () => {
  if (!(await loadPlaywright())) { skip = true; return; }
  c = await capture({ engine: 'chromium', classicScrollbars: true, shortcuts: SET, ref: process.env.SHORTCUT_PICKER_REF || undefined });
}, { timeout: 300000 });

test(`capture opened the picker with ${COUNT} tiles at 1280x800`, (t) => {
  if (skip) return t.skip('playwright not available');
  assert.deepEqual(c.viewport, VIEWPORT);
  assert.equal(VIEWPORT.width, 1280);
  assert.equal(VIEWPORT.height, 800);
  assert.deepEqual(c.pageErrors, []);
  assert.equal(c.openState.tiles, COUNT);
});

test(`.shortcut-picker-popup scrollHeight <= clientHeight with ${COUNT} shortcuts`, (t) => {
  if (skip) return t.skip('playwright not available');
  const o = c.openState;
  assert.ok(o.scrollHeight <= o.clientHeight,
    `popup scrolls: scrollHeight ${o.scrollHeight} > clientHeight ${o.clientHeight} (${o.tiles} tiles in ${o.columns} columns, rect ${JSON.stringify(o.rect)})`);
});
