import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { shortcutGridDims } from './shortcut-picker-grid.js';

const dir = dirname(fileURLToPath(import.meta.url));

// Issue #404: the picker grid should be as close to square as possible,
// leaning taller than wide: rows = ceil(sqrt(n)), cols = ceil(n / rows).
test('perfect squares are square', () => {
  assert.deepEqual(shortcutGridDims(1), { rows: 1, cols: 1 });
  assert.deepEqual(shortcutGridDims(4), { rows: 2, cols: 2 });
  assert.deepEqual(shortcutGridDims(9), { rows: 3, cols: 3 });
  assert.deepEqual(shortcutGridDims(36), { rows: 6, cols: 6 });
});

test('non-squares lean taller than wide', () => {
  assert.deepEqual(shortcutGridDims(2), { rows: 2, cols: 1 });
  assert.deepEqual(shortcutGridDims(3), { rows: 2, cols: 2 });
  assert.deepEqual(shortcutGridDims(5), { rows: 3, cols: 2 });
  assert.deepEqual(shortcutGridDims(10), { rows: 4, cols: 3 });
  assert.deepEqual(shortcutGridDims(30), { rows: 6, cols: 5 });
  assert.deepEqual(shortcutGridDims(37), { rows: 7, cols: 6 });
});

test('rows are never fewer than columns and the grid holds every shortcut', () => {
  for (let n = 1; n <= 200; n++) {
    const { rows, cols } = shortcutGridDims(n);
    assert.ok(rows >= cols, `n=${n}: rows ${rows} < cols ${cols}`);
    assert.ok(rows * cols >= n, `n=${n}: ${rows}x${cols} too small`);
    assert.ok(rows - cols <= 1, `n=${n}: ${rows}x${cols} not near-square`);
  }
});

test('empty, negative or bad input yields an empty grid', () => {
  assert.deepEqual(shortcutGridDims(0), { rows: 0, cols: 0 });
  assert.deepEqual(shortcutGridDims(-3), { rows: 0, cols: 0 });
  assert.deepEqual(shortcutGridDims(undefined), { rows: 0, cols: 0 });
  assert.deepEqual(shortcutGridDims(NaN), { rows: 0, cols: 0 });
});

test('module is loaded by index.html and exposed on window', () => {
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  assert.match(html, /<script type="module" src="\/shortcut-picker-grid\.js"><\/script>/);
  const src = readFileSync(join(dir, 'shortcut-picker-grid.js'), 'utf8');
  assert.match(src, /window\._ccShortcutGridDims\s*=\s*shortcutGridDims/);
});

test('popup binds the computed column count as --shortcut-cols', () => {
  // Whether the closed picker stays hidden with this binding is checked in the
  // browser (repro/shortcut-picker-double-click/grid-fit.test.mjs).
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  const popup = html.match(/<div class="shortcut-picker-popup"[^>]*>/)[0];
  assert.match(popup, /:style="[^"]*--shortcut-cols[^"]*shortcutGridCols\(\)/);
});

test('app.js delegates to the grid module instead of copying the formula', () => {
  const app = readFileSync(join(dir, 'app.js'), 'utf8');
  const body = app.match(/shortcutGridCols\(\)\s*\{([\s\S]*?)\n    \},/);
  assert.ok(body, 'shortcutGridCols() method missing');
  assert.match(body[1], /_ccShortcutGridDims/);
  assert.doesNotMatch(body[1], /Math\.sqrt/, 'formula duplicated outside shortcut-picker-grid.js');
});

test('empty picker gets the --empty modifier, which outranks the mobile rule', () => {
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  const popup = html.match(/<div class="shortcut-picker-popup"[^>]*>/)[0];
  assert.match(popup, /:class="\{\s*'shortcut-picker-popup--empty'\s*:\s*shortcuts\.length === 0\s*\}"/);
  const css = readFileSync(join(dir, 'style.css'), 'utf8');
  const rule = css.match(/\.shortcut-picker-popup\.shortcut-picker-popup--empty\s*\{([^}]*)\}/);
  assert.ok(rule, 'compound .shortcut-picker-popup.shortcut-picker-popup--empty rule missing');
  assert.match(rule[1], /grid-template-columns:\s*minmax\(240px,\s*1fr\)/);
});

test('CSS grids derive columns from --shortcut-cols but drop columns rather than shrink tiles', () => {
  const css = readFileSync(join(dir, 'style.css'), 'utf8');
  const rules = [...css.matchAll(/\.shortcut-picker-popup\s*\{[^}]*\}/g)].map((m) => m[0]);
  const withCols = rules
    .map((rule) => ({ rule, cols: (rule.match(/grid-template-columns:\s*([^;]+);/) || [])[1] }))
    .filter((r) => r.cols);
  assert.ok(withCols.length >= 2, 'expected desktop and mobile popup rules to declare grid-template-columns');
  for (const { rule, cols } of withCols) {
    // auto-fill, with --shortcut-cols setting the width (desktop) or the
    // track minimum (mobile), and a 48px floor so tiles never overlap.
    assert.match(cols, /repeat\(\s*auto-fill/);
    assert.match(cols, /48px/);
    assert.match(rule, /var\(--shortcut-cols/);
  }
});
