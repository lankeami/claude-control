// Issue #404 review round 1: the near-square shortcut grid must adapt when
// it does not fit. Tiles never overlap, never shrink below 48px, never spill
// sideways, the column count stays near-square when it fits, and the empty
// state reads on one line. The closed picker stays hidden.
//
// Run: node --test repro/shortcut-picker-double-click/grid-fit.test.mjs
// Needs Go and Playwright; skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { gridFit, SCENARIOS } from './grid-fit.mjs';
import { loadPlaywright } from '../mobile-textarea-scroll/capture.mjs';
import { shortcutGridDims } from '../../server/web/static/shortcut-picker-grid.js';

let results = null;
let skip = false;

before(async () => {
  if (!(await loadPlaywright())) { skip = true; return; }
  results = await gridFit({ ref: process.env.SHORTCUT_PICKER_REF || undefined });
}, { timeout: 600000 });

const overlaps = (a, b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5
  && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5;

for (const sc of SCENARIOS) {
  const r = () => results.find((x) => x.name === sc.name);

  test(`${sc.name}: picker is hidden until opened`, (t) => {
    if (skip) return t.skip('playwright not available');
    assert.deepEqual(r().pageErrors, []);
    assert.equal(r().closedDisplay, 'none');
    assert.equal(r().open.display, 'grid');
  });

  if (sc.count === 0) {
    test(`${sc.name}: empty-state message ${sc.mobile ? 'spans the sheet' : 'reads on one line'}`, (t) => {
      if (skip) return t.skip('playwright not available');
      const e = r().open.empty;
      assert.ok(e, 'empty-state message rendered');
      assert.ok(e.w >= 240, `message box only ${e.w}px wide`);
      // The phone sheet is narrower than the message, so it may wrap there.
      if (!sc.mobile) assert.ok(e.h <= e.lineHeight * 1.5 + 32, `message wraps: height ${e.h}, line-height ${e.lineHeight}`);
    });
    continue;
  }

  test(`${sc.name}: tiles do not overlap, stay >= 48px and do not spill sideways`, (t) => {
    if (skip) return t.skip('playwright not available');
    const o = r().open;
    assert.equal(o.items.length, sc.count);
    for (const it of o.items) assert.ok(it.w >= 47.5, `tile only ${it.w}px wide (${o.columns} columns)`);
    for (let i = 0; i < o.items.length; i++) {
      for (let j = i + 1; j < o.items.length; j++) {
        assert.ok(!overlaps(o.items[i], o.items[j]), `tiles ${i} and ${j} overlap (${o.columns} columns)`);
      }
    }
    assert.ok(o.scrollWidth <= o.clientWidth, `popup scrolls sideways: ${o.scrollWidth} > ${o.clientWidth}`);
    for (const it of o.items) {
      assert.ok(it.right <= o.rect.right + 0.5 && it.left >= o.rect.left - 0.5, 'tile outside the popup');
    }
  });

  if (!sc.mobile && sc.barWidth) {
    test(`${sc.name}: popup fits the narrowed chat column`, (t) => {
      if (skip) return t.skip('playwright not available');
      const o = r().open;
      assert.ok(o.rect.w <= r().barContentWidth + 0.5, `popup ${o.rect.w}px wider than column ${r().barContentWidth}px`);
    });
  }

  // Where the near-square shape fits, the column count must match it.
  const fits = sc.mobile ? shortcutGridDims(sc.count).cols <= 6 : (!sc.barWidth && shortcutGridDims(sc.count).cols <= 11);
  if (fits) {
    test(`${sc.name}: near-square column count (${shortcutGridDims(sc.count).cols})`, (t) => {
      if (skip) return t.skip('playwright not available');
      assert.equal(r().open.columns, shortcutGridDims(sc.count).cols);
    });
  } else {
    test(`${sc.name}: column count drops below the near-square count to fit`, (t) => {
      if (skip) return t.skip('playwright not available');
      assert.ok(r().open.columns < shortcutGridDims(sc.count).cols, `${r().open.columns} columns`);
      assert.ok(r().open.columns >= 1);
    });
  }
}
