import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const css = readFileSync(join(dir, 'style.css'), 'utf8');

// Issue #399: the desktop shortcut picker was capped at 400x320px, so a full
// set of shortcuts forced the grid to scroll. The desktop rule (the first,
// non-media-query .shortcut-picker-popup block) must be wider and taller.
const mobileStart = css.indexOf('/* Mobile shortcut picker');
assert.ok(mobileStart > 0, 'mobile shortcut picker media block not found');
const desktopRule = css.slice(0, mobileStart).match(/\.shortcut-picker-popup\s*\{[^}]*\}/)[0];
const mobileRule = css.slice(mobileStart).match(/\.shortcut-picker-popup\s*\{[^}]*\}/)[0];

function decl(rule, prop) {
  const m = rule.match(new RegExp(`(?:^|[;{\\s])${prop}\\s*:\\s*([^;]+);`));
  return m ? m[1].trim() : null;
}

function maxPx(value) {
  const nums = [...value.matchAll(/(\d+(?:\.\d+)?)px/g)].map((m) => Number(m[1]));
  return nums.length ? Math.max(...nums) : 0;
}

test('desktop popup drops the old 400px / 320px caps', () => {
  assert.doesNotMatch(desktopRule, /max-width:\s*400px/);
  assert.doesNotMatch(desktopRule, /max-height:\s*320px/);
});

test('desktop popup is wide enough for more columns', () => {
  const width = decl(desktopRule, 'width');
  assert.ok(width, 'desktop popup should set an explicit width');
  assert.ok(maxPx(width) >= 640, `width ${width} should allow >= 640px`);
  // Must stay viewport-bounded so it never spills off-screen.
  assert.match(width, /vw/);
});

test('desktop popup height is viewport-based, not a small fixed cap', () => {
  const maxHeight = decl(desktopRule, 'max-height');
  assert.ok(maxHeight, 'desktop popup should set max-height');
  assert.match(maxHeight, /vh/);
  assert.ok(maxPx(maxHeight) >= 480, `max-height ${maxHeight} should allow >= 480px`);
});

test('mobile popup resets the desktop width to fill the bottom sheet', () => {
  assert.match(mobileRule, /(?:^|[;{\s])width:\s*auto;/);
  assert.match(mobileRule, /max-width:\s*100%/);
});

test('mobile bottom sheet is tall enough for a typical shortcut set', () => {
  // 45vh scrolled ~30 tiles on a 667px-tall phone (6 rows ~366px > 300px).
  const maxHeight = decl(mobileRule, 'max-height');
  assert.ok(maxHeight, 'mobile popup should set max-height');
  const vh = Number((maxHeight.match(/(\d+(?:\.\d+)?)vh/) || [])[1] || 0);
  assert.ok(vh >= 60, `mobile max-height ${maxHeight} should be >= 60vh`);
});

test('desktop popup keeps overflow-y: auto as a fallback', () => {
  assert.equal(decl(desktopRule, 'overflow-y'), 'auto');
});
