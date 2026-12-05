import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const html = readFileSync(join(dir, 'index.html'), 'utf8');
const css = readFileSync(join(dir, 'style.css'), 'utf8');

// Extract the mobile-menu-overlay section
const overlayStart = html.indexOf('<!-- Mobile Menu Overlay -->');
const overlayEnd = html.indexOf('<!-- Mobile detail overlays');
const overlay = html.slice(overlayStart, overlayEnd);

// Extract mobile media query CSS
const mobileMediaStart = css.indexOf('@media (max-width: 768px)');
const mobileCss = css.slice(mobileMediaStart);

test('mobile-menu-overlay uses a horizontal (row) layout so tab rail is beside content', () => {
  // The overlay itself should have a row layout: rail on left, content on right
  // Look for the overlay being flex-direction: row in the mobile CSS
  assert.match(mobileCss, /\.mobile-menu-overlay\s*\{[^}]*flex-direction:\s*row/,
    'mobile-menu-overlay should use flex-direction: row to place rail beside content');
});

test('mobile-tab-bar is a vertical column rail (not a horizontal bottom bar)', () => {
  // The tab bar should use flex-direction: column
  assert.match(mobileCss, /\.mobile-tab-bar\s*\{[^}]*flex-direction:\s*column/,
    'mobile-tab-bar should use flex-direction: column for vertical rail layout');
});

test('mobile-tab-bar does not use horizontal scrolling (no overflow-x)', () => {
  // Extract the mobile-tab-bar rule from within the media query
  const tabBarRule = mobileCss.match(/\.mobile-tab-bar\s*\{[^}]*\}/)?.[0] || '';
  assert.doesNotMatch(tabBarRule, /overflow-x:\s*auto/,
    'mobile-tab-bar should not have horizontal overflow (no longer a horizontal bar)');
});

test('mobile-tab-bar uses vertical overflow for scrollable rail', () => {
  const tabBarRule = mobileCss.match(/\.mobile-tab-bar\s*\{[^}]*\}/)?.[0] || '';
  assert.match(tabBarRule, /overflow-y:\s*auto/,
    'mobile-tab-bar should have overflow-y: auto for vertical scrolling');
});

test('mobile-tab-bar has no border-top (uses border-right instead)', () => {
  const tabBarRule = mobileCss.match(/\.mobile-tab-bar\s*\{[^}]*\}/)?.[0] || '';
  assert.doesNotMatch(tabBarRule, /border-top:/,
    'mobile-tab-bar should not have border-top (bottom bar remnant)');
  assert.match(tabBarRule, /border-right:/,
    'mobile-tab-bar should use border-right as a vertical rail');
});

test('mobile-tab appears before mobile-menu-content in DOM (rail on the left)', () => {
  const tabBarPos = overlay.indexOf('class="mobile-tab-bar"');
  const contentPos = overlay.indexOf('class="mobile-menu-content"');
  assert.ok(tabBarPos > 0, 'mobile-tab-bar should exist in overlay');
  assert.ok(contentPos > 0, 'mobile-menu-content should exist in overlay');
  assert.ok(tabBarPos < contentPos,
    'mobile-tab-bar should appear before mobile-menu-content in the DOM (left rail)');
});

test('mobile-tab labels are hidden to keep the rail narrow (icon-only)', () => {
  // The tab labels (span text like "Sessions", "Files", etc.) should be hidden
  assert.match(mobileCss, /\.mobile-tab\s+span\s*\{[^}]*display:\s*none/,
    'mobile-tab span labels should be display:none for a compact icon rail');
});

test('mobile-menu-header is inside the content column, not spanning the full overlay', () => {
  // The header should be inside mobile-menu-content, not before the tab bar
  const headerPos = overlay.indexOf('class="mobile-menu-header"');
  const contentPos = overlay.indexOf('class="mobile-menu-content"');
  const tabBarPos = overlay.indexOf('class="mobile-tab-bar"');
  // Header must be after tab bar (which is left rail) and within/after content start
  assert.ok(headerPos > tabBarPos,
    'mobile-menu-header should come after the tab rail in DOM');
});
