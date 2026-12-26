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

test('mobile .main has min-height: 0 for flex containment', () => {
  // min-height: 0 lives inside the mobile media query so the flex column
  // layout stays contained when the keyboard is open.  On desktop the
  // dashboard is a flex row so it is not needed.
  //
  // Find the second @media (max-width: 768px) block — the main layout one
  // (the first one only targets skill action buttons).
  const mediaRegex = /@media\s*\(max-width:\s*768px\)\s*\{/g;
  const blocks = [];
  let m;
  while ((m = mediaRegex.exec(css)) !== null) {
    blocks.push(m.index);
  }
  // The main mobile block is the large one; find it by scanning for the
  // .main rule within each block's extent.
  let found = false;
  for (const startIdx of blocks) {
    // Extract a generous slice from the block start
    const slice = css.slice(startIdx, startIdx + 8000);
    if (/\.main\s*\{[^}]*min-height:\s*0/.test(slice)) {
      found = true;
      break;
    }
  }
  assert.ok(
    found,
    '.main must have min-height: 0 inside a mobile @media (max-width: 768px) block'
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

// Issue #388: keyboard-dismiss layout restoration.
// After the iPad keyboard closes, --app-height must reset to the full viewport
// height so no empty gap remains.  The JS side handles this by removing the
// --app-height property (letting the CSS fallback 100dvh take over), which we
// verify here by checking that app.js contains the removeProperty call.
const appJs = readFileSync(join(dir, 'app.js'), 'utf8');

test('app.js removes --app-height on keyboard dismiss (restores full viewport)', () => {
  assert.ok(
    appJs.includes("removeProperty('--app-height')"),
    'app.js must call removeProperty(\'--app-height\') when the keyboard is dismissed ' +
    'so the CSS fallback 100dvh takes over and no stale pixel value or gap remains'
  );
});

test('app.js compares visualViewport.height to innerHeight for keyboard-dismiss detection', () => {
  assert.ok(
    appJs.includes('innerHeight'),
    'app.js updateViewport must reference window.innerHeight to detect when the keyboard is fully dismissed'
  );
});

// --- Tier: keyboard dismiss edge cases ---

test('app.js listens for orientationchange to recalculate viewport on iPad rotation', () => {
  // When the iPad is rotated while the keyboard is open, the viewport
  // dimensions change but iOS may not fire a visualViewport resize in time.
  // Listening for orientationchange (or the equivalent) ensures the layout
  // is recalculated.
  assert.ok(
    appJs.includes('orientationchange'),
    'app.js must listen for orientationchange to handle iPad rotation while keyboard is open'
  );
});

test('app.js removes --viewport-offset-top on keyboard dismiss', () => {
  // When the keyboard closes, --viewport-offset-top should be cleaned up
  // (removed or set to 0px) so stale offset values do not interfere with
  // the layout.
  assert.ok(
    appJs.includes("removeProperty('--viewport-offset-top')") ||
    appJs.includes("setProperty('--viewport-offset-top', '0px')"),
    'app.js must reset --viewport-offset-top when the keyboard is dismissed ' +
    '(either removeProperty or set to 0px)'
  );
});

test('app.js adds a blur listener on textarea/input to trigger viewport reset', () => {
  // iOS Safari sometimes delays the visualViewport resize event after the
  // keyboard closes.  Listening for blur on input elements ensures we
  // recalculate promptly when the user taps away from the text field.
  assert.ok(
    appJs.includes('blur') && appJs.includes('updateViewport'),
    'app.js must listen for blur events and call updateViewport so the layout ' +
    'resets promptly when the keyboard is dismissed by tapping outside the input'
  );
});
