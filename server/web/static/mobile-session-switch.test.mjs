import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const html = readFileSync(join(dir, 'index.html'), 'utf8');

// Extract the main header section - from the non-editing h2 template to the turns-monitor
const h2TemplateStart = html.indexOf('x-if="!selectedSessionId || editingSessionName !== selectedSessionId"');
const h2TemplateEnd = html.indexOf('</template>', h2TemplateStart);
const h2Section = html.slice(h2TemplateStart, h2TemplateEnd);

// Broader section: main-header div including siblings after the template (for the chevron)
const mainHeaderStart = html.indexOf('class="main-header"');
const turnsMonitorPos = html.indexOf('class="turns-monitor', mainHeaderStart);
const mainHeaderSection = html.slice(mainHeaderStart, turnsMonitorPos);

test('main header session name h2 has a click handler for mobile session switching', () => {
  // The h2 that shows the session name should have a @click handler
  // that opens the mobile menu to the sessions tab
  assert.match(h2Section, /@click/,
    'h2 should have a @click handler for mobile session switching');
});

test('main header click handler opens mobile menu to sessions tab', () => {
  // The handler should set mobileTab to sessions and open the mobile menu
  assert.match(h2Section, /mobileTab\s*=\s*'sessions'/,
    'click handler should switch to sessions tab');
  assert.match(h2Section, /mobileMenuOpen\s*=\s*true/,
    'click handler should open the mobile menu');
});

test('main header h2 preserves dblclick handler for renaming', () => {
  assert.match(h2Section, /@dblclick/,
    'h2 should still have @dblclick for renaming on desktop');
});

test('main header h2 has a dropdown chevron for mobile discoverability', () => {
  // There should be a visual indicator (chevron/arrow) near the session name
  // to hint it is tappable on mobile (placed as a sibling after the h2 template)
  assert.match(mainHeaderSection, /session-switch-chevron/,
    'there should be a session-switch-chevron element for mobile session switching');
});

// Extract mobile CSS
const css = readFileSync(join(dir, 'style.css'), 'utf8');

test('session-switch-chevron is hidden on desktop', () => {
  // The chevron should be display:none by default (desktop)
  assert.match(css, /\.session-switch-chevron\s*\{[^}]*display:\s*none/,
    'session-switch-chevron should be hidden by default on desktop');
});

test('session-switch-chevron is visible on mobile', () => {
  // Inside the mobile media query, the chevron should be shown
  const mobileMediaStart = css.indexOf('@media (max-width: 768px)');
  const mobileCss = css.slice(mobileMediaStart);
  assert.match(mobileCss, /\.session-switch-chevron\s*\{[^}]*display:\s*(inline|inline-block|flex|block)/,
    'session-switch-chevron should be visible on mobile');
});
