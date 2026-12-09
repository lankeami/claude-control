import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const html = readFileSync(join(dir, 'index.html'), 'utf8');

// Extract the mobile Files tab content from the mobile-menu-overlay.
// The mobile overlay starts at "<!-- Mobile Menu Overlay -->" and the
// Files tab is between "<!-- Files Tab -->" and "<!-- Issues Tab -->".
const mobileOverlay = html.slice(html.indexOf('<!-- Mobile Menu Overlay -->'));
const mobileFiles = mobileOverlay.slice(
  mobileOverlay.indexOf('<!-- Files Tab -->'),
  mobileOverlay.indexOf('<!-- Issues Tab -->')
);

// Also read app.js to verify the data layer supports the filter.
const appJs = readFileSync(join(dir, 'app.js'), 'utf8');

test('mobile Files tab has a text filter input bound to filesTextFilter', () => {
  // The desktop sidebar has an <input x-model="filesTextFilter"> for filtering
  // the file tree. The mobile Files tab must have the same input so users can
  // filter files on mobile devices.
  assert.match(
    mobileFiles,
    /x-model="filesTextFilter"/,
    'mobile Files tab must contain an input with x-model="filesTextFilter"'
  );
});

test('mobile Files tab filter input has a clear button', () => {
  // Like desktop, the mobile filter must have a clear (x) button that resets
  // the filter text.
  assert.match(
    mobileFiles,
    /filesTextFilter\s*=\s*''/,
    'mobile Files tab must have a clear button that resets filesTextFilter'
  );
});

test('mobile Files tab filter input is an <input> element (not a div or span)', () => {
  // The filter must be an actual <input> so it accepts keyboard input on mobile.
  const inputPattern = /<input[^>]*x-model="filesTextFilter"/;
  assert.match(
    mobileFiles,
    inputPattern,
    'filesTextFilter binding must be on an <input> element'
  );
});

test('mobile Files tab filter has correct placeholder text', () => {
  assert.match(
    mobileFiles,
    /placeholder="Filter files\.\.\."/,
    'mobile Files filter must have placeholder "Filter files..."'
  );
});

test('mobile Files tab renders file tree using visibleFileNodes (which respects filesTextFilter)', () => {
  // The file tree must iterate over visibleFileNodes, not raw fileTreeData,
  // because visibleFileNodes is the computed property that applies the
  // filesTextFilter. Without this, typing in the filter has no effect.
  assert.match(
    mobileFiles,
    /x-for="node in visibleFileNodes"/,
    'mobile Files tab must iterate visibleFileNodes, not fileTreeData directly'
  );
});

test('visibleFileNodes computed property uses filesTextFilter', () => {
  // The visibleFileNodes getter in app.js must reference filesTextFilter
  // so that the mobile filter input actually narrows the file list.
  const getterMatch = appJs.match(/get\s+visibleFileNodes\s*\(\)\s*\{([\s\S]*?)\n\s{4}\}/);
  assert.ok(getterMatch, 'app.js must have a visibleFileNodes getter');
  assert.match(
    getterMatch[1],
    /filesTextFilter/,
    'visibleFileNodes getter must reference filesTextFilter'
  );
});

test('filesTextFilter is initialized in Alpine data', () => {
  // The Alpine.js data object must initialize filesTextFilter to avoid
  // undefined errors when the filter input binds to it.
  assert.match(
    appJs,
    /filesTextFilter:\s*['"]['"],?/,
    'app.js data must initialize filesTextFilter as empty string'
  );
});

test('mobile Files tab filter is conditionally shown when files exist', () => {
  // The filter input container should be shown only when there are files
  // to filter (fileTreeData.length > 0), matching the desktop behavior.
  assert.match(
    mobileFiles,
    /x-show="fileTreeData\.length\s*>\s*0"/,
    'filter container must be gated by x-show="fileTreeData.length > 0"'
  );
});
