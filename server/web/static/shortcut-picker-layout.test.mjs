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

test('desktop popup sizes to its near-square grid, capped to the chat column', () => {
  // #404: width follows the computed column count instead of a fixed 720px,
  // so the grid is near-square rather than a wide 11-column strip.
  assert.match(decl(desktopRule, 'width'), /var\(--shortcut-cols/);
  const caps = [...desktopRule.matchAll(/(?:^|[;{\s])max-width\s*:\s*([^;]+);/g)].map((m) => m[1]);
  assert.ok(caps.length >= 1, 'desktop popup should set max-width');
  for (const cap of caps) {
    assert.ok(maxPx(cap) >= 640, `max-width ${cap} should allow >= 640px`);
  }
  // Must stay bounded so it never spills off-screen.
  assert.ok(caps.some((c) => /vw/.test(c)), 'vw fallback cap missing');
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
