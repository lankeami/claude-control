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
  const html = readFileSync(join(dir, 'index.html'), 'utf8');
  const popup = html.match(/<div class="shortcut-picker-popup"[^>]*>/)[0];
  assert.match(popup, /--shortcut-cols/);
  assert.match(popup, /shortcutGridCols\(\)/);
  // A string :style replaces the whole style attribute, wiping the inline
  // display:none that x-show sets, so the closed picker would stay visible.
  // Object syntax merges via style.setProperty.
  assert.match(popup, /:style="\{\s*'--shortcut-cols'\s*:\s*shortcutGridCols\(\)\s*\}"/);
  const app = readFileSync(join(dir, 'app.js'), 'utf8');
  assert.match(app, /shortcutGridCols\(\)\s*\{/);
});

test('CSS grids use the computed column count, not auto-fill', () => {
  const css = readFileSync(join(dir, 'style.css'), 'utf8');
  const rules = [...css.matchAll(/\.shortcut-picker-popup\s*\{[^}]*\}/g)].map((m) => m[0]);
  assert.ok(rules.length >= 2, 'expected desktop and mobile popup rules');
  for (const rule of rules) {
    const cols = rule.match(/grid-template-columns:\s*([^;]+);/);
    if (!cols) continue;
    assert.doesNotMatch(cols[1], /auto-fill/);
    assert.match(cols[1], /repeat\(\s*var\(--shortcut-cols/);
  }
});
