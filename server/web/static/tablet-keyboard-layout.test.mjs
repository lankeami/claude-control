import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const css = readFileSync(join(dir, 'style.css'), 'utf8');

// Extract the base (non-media-query) .dashboard rule.
// We need the FIRST .dashboard rule that is NOT inside an @media block.
function getBaseRule(selector) {
  // Find all occurrences of the selector rule
  const regex = new RegExp(selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*\\{[^}]*\\}', 'g');
  const matches = [...css.matchAll(regex)];
  for (const m of matches) {
    // Check if this match is inside an @media block by looking at preceding text
    const before = css.slice(0, m.index);
    // Count unclosed @media blocks: each @media adds +1, each } after it -1
    // Simple heuristic: not inside @media if no unmatched @media before it
    const mediaStarts = (before.match(/@media\s*\([^)]*\)\s*\{/g) || []).length;
    // Count closing braces that follow @media blocks (approximate)
    const afterLastMedia = before.lastIndexOf('@media');
    if (afterLastMedia === -1) {
      return m[0]; // No @media before, this is the base rule
    }
    // More robust: check if the last @media block is still open
    const textAfterLastMedia = before.slice(afterLastMedia);
    let depth = 0;
    for (const ch of textAfterLastMedia) {
      if (ch === '{') depth++;
      if (ch === '}') depth--;
    }
    if (depth <= 0) {
      return m[0]; // All @media blocks are closed, this is base scope
    }
  }
  return null;
}

const baseDashboard = getBaseRule('.dashboard');
const baseMain = getBaseRule('.main');

// Issue #388: On iPad (wider than 768px), the on-screen keyboard pushes
// content down because .dashboard uses a fixed height: 100vh instead of
// var(--app-height, 100dvh). The JS already sets --app-height on all
// viewports via visualViewport, but the CSS only consumed it inside
// @media (max-width: 768px).

test('base .dashboard uses --app-height for height (not just 100vh)', () => {
  assert.ok(baseDashboard, '.dashboard base rule must exist');
  assert.match(
    baseDashboard,
    /height:\s*var\(--app-height/,
    '.dashboard must use var(--app-height, ...) in base styles so tablets respect keyboard height'
  );
});

test('base .dashboard has overflow: hidden to contain layout', () => {
  assert.ok(baseDashboard, '.dashboard base rule must exist');
  assert.match(
    baseDashboard,
    /overflow:\s*hidden/,
    '.dashboard must have overflow: hidden in base styles so content does not scroll behind keyboard'
  );
});

test('base .main has min-height: 0 for flex containment', () => {
  assert.ok(baseMain, '.main base rule must exist');
  assert.match(
    baseMain,
    /min-height:\s*0/,
    '.main must have min-height: 0 in base styles so flex column layout stays contained at all viewport widths'
  );
});

test('base .dashboard is a flex column layout', () => {
  assert.ok(baseDashboard, '.dashboard base rule must exist');
  assert.match(
    baseDashboard,
    /display:\s*flex/,
    '.dashboard must use flex layout'
  );
});
