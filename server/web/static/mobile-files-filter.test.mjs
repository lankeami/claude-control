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
