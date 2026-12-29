// Issue #399 verification matrix: desktop 1280x800 and 1024x768, phone
// 390x844, each in light and dark mode. Saves a screenshot per cell
// (SHORTCUT_PICKER_SHOTS=<dir>, default $TMPDIR/cc-399-shots).
//
// Run: node --test repro/shortcut-picker-double-click/verify.test.mjs
// Against the pre-fix CSS (red: desktop picker scrolls):
//   SHORTCUT_PICKER_REF=772c204^ node --test repro/shortcut-picker-double-click/verify.test.mjs
// Needs Go and Playwright; skips when Playwright cannot be found.
import { test, before } from 'node:test';
import assert from 'node:assert/strict';
import { existsSync } from 'node:fs';
import { verify, VIEWPORTS, SCHEMES, SET, INSERT_INDEX, SEND_INDEX } from './verify.mjs';
import { loadPlaywright } from '../mobile-textarea-scroll/capture.mjs';

let cells = null;
let skip = false;

before(async () => {
  if (!(await loadPlaywright())) { skip = true; return; }
  cells = await verify({
    shotDir: process.env.SHORTCUT_PICKER_SHOTS || undefined,
    ref: process.env.SHORTCUT_PICKER_REF || undefined,
  });
}, { timeout: 600000 });

for (const vp of VIEWPORTS) {
  for (const scheme of SCHEMES) {
    const label = `${vp.name} ${scheme}`;
    const cell = () => cells.find((c) => c.name === vp.name && c.scheme === scheme);

    test(`${label}: picker opens with every tile, no inner scroll, inside the viewport`, (t) => {
      if (skip) return t.skip('playwright not available');
      const c = cell();
      assert.deepEqual(c.pageErrors, []);
      const o = c.open;
      assert.ok(o.visible);
      assert.equal(o.tiles, SET.length);
      assert.ok(o.scrollHeight <= o.clientHeight,
        `popup scrolls: scrollHeight ${o.scrollHeight} > clientHeight ${o.clientHeight} (${o.columns} columns, rect ${JSON.stringify(o.rect)})`);
      assert.ok(o.rect.top >= 0 && o.rect.left >= 0, `popup clipped: ${JSON.stringify(o.rect)}`);
      assert.ok(o.rect.right <= o.viewport.w && o.rect.bottom <= o.viewport.h, `popup overflows viewport ${JSON.stringify(o.viewport)}: ${JSON.stringify(o.rect)}`);
      assert.deepEqual(o.unreachable, [], `tiles clipped or covered (not hit at their centre): ${o.unreachable.join(', ')}; popup ${JSON.stringify(o.rect)}`);
      assert.ok(existsSync(c.screenshot), 'screenshot written');
    });

    test(`${label}: popup follows the ${scheme} colour scheme`, (t) => {
      if (skip) return t.skip('playwright not available');
      const l = cell().open.backgroundLuminance;
      if (scheme === 'dark') assert.ok(l < 0.5, `dark popup background too light (${cell().open.background})`);
      else assert.ok(l > 0.5, `light popup background too dark (${cell().open.background})`);
    });

    if (vp.mobile) {
      test(`${label}: bottom sheet with a full-screen backdrop beneath it`, (t) => {
        if (skip) return t.skip('playwright not available');
        const o = cell().open;
        assert.equal(o.backdrop.display, 'block');
        assert.equal(o.backdrop.rect.w, o.viewport.w);
        assert.equal(o.backdrop.rect.h, o.viewport.h);
        assert.ok(o.popupZ > o.backdrop.zIndex, 'sheet above backdrop');
        assert.equal(o.rect.bottom, o.viewport.h, 'sheet docked to the bottom');
        assert.equal(o.rect.w, o.viewport.w, 'sheet spans the width');
        assert.equal(cell().backdropDismiss.pickerOpen, false, 'tapping the backdrop closes the sheet');
      });

      test(`${label}: near-square grid on the phone sheet (#404)`, (t) => {
        if (skip) return t.skip('playwright not available');
        const rows = Math.ceil(Math.sqrt(SET.length));
        assert.equal(cell().open.columns, Math.ceil(SET.length / rows), `${cell().open.columns} columns`);
      });
    } else {
      test(`${label}: no backdrop on desktop and a near-square grid (#404)`, (t) => {
        if (skip) return t.skip('playwright not available');
        const o = cell().open;
        assert.equal(o.backdrop.display, 'none');
        // #404: rows = ceil(sqrt(n)), cols = ceil(n / rows) -> 32 tiles = 6 cols.
        const rows = Math.ceil(Math.sqrt(SET.length));
        assert.equal(o.columns, Math.ceil(SET.length / rows), `${o.columns} columns`);
      });
    }

    test(`${label}: picker is display:none before opening and after closing`, (t) => {
      if (skip) return t.skip('playwright not available');
      assert.equal(cell().closedBefore, 'none');
      assert.equal(cell().afterSend.display, 'none');
    });

    test(`${label}: insert-mode tile fills the prompt and keeps the picker open`, (t) => {
      if (skip) return t.skip('playwright not available');
      const a = cell().afterInsert;
      assert.ok(a.prompt.includes(SET[INSERT_INDEX].value), `prompt was ${JSON.stringify(a.prompt)}`);
      assert.equal(a.pickerOpen, true);
      assert.deepEqual(a.sent, []);
    });

    test(`${label}: one ${vp.mobile ? 'tap' : 'click'} on a send tile sends it and closes the picker`, (t) => {
      if (skip) return t.skip('playwright not available');
      const a = cell().afterSend;
      assert.deepEqual(a.sent, [SET[SEND_INDEX].value]);
      assert.equal(a.pickerOpen, false);
    });
  }
}
