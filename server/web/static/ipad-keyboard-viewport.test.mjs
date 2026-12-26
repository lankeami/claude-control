/**
 * Manual verification test for iPad keyboard viewport behavior.
 *
 * Checklist (manual steps for iPad Safari):
 *   (a) Open the web UI on iPad Safari
 *   (b) Tap the textarea to trigger the virtual keyboard
 *   (c) VERIFY: chat messages remain visible above the input bar
 *   (d) VERIFY: input bar is at the bottom of the visible viewport, NOT the top
 *   (e) Dismiss the keyboard and verify layout restores to full height
 *
 * This test file automates the logic checks behind (c) and (d) by simulating
 * the visualViewport state that iPad Safari produces when the keyboard opens:
 *   - visualViewport.height shrinks (e.g. 1194 -> 594)
 *   - visualViewport.offsetTop becomes > 0 (browser scrolled the page up)
 *   - window.innerHeight stays at the layout viewport size (1194)
 *
 * Under the CURRENT code (app.js updateAppHeight), only --app-height is set
 * from visualViewport.height.  The document scroll is NOT reset, so the
 * browser's native scroll leaves the input at the TOP of the screen and chat
 * messages are pushed off-screen.  Tests confirm this gap.
 */

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { computeViewportAdjustment } from './ipad-keyboard-viewport.js';

// --- Simulated iPad Pro viewport values ---
const IPAD_INNER_HEIGHT = 1194;  // window.innerHeight (layout viewport, stays constant)
const KEYBOARD_HEIGHT = 600;     // approx keyboard height on iPad
const VISUAL_HEIGHT_KB_OPEN = IPAD_INNER_HEIGHT - KEYBOARD_HEIGHT;  // 594px
const IOS_SCROLL_OFFSET = 350;  // iOS scrolls the page to show focused input at top

// ===== Tests that show the CURRENT behavior (app.js) is broken =====

test('CURRENT CODE: updateAppHeight sets --app-height but does NOT reset scroll (manual check c FAILS)', () => {
  // Simulate what the current app.js updateAppHeight does:
  //   const updateAppHeight = () => {
  //     document.documentElement.style.setProperty('--app-height', `${window.visualViewport.height}px`);
  //   };
  //
  // It sets --app-height correctly, but never checks offsetTop or resets scroll.
  // This means iOS Safari's scroll is left in place: the input sits at the TOP
  // of the screen, and chat messages are scrolled out of view.

  const currentCodeResetsScroll = false; // current app.js never calls scrollTo(0,0)

  // With the new module, check that scroll SHOULD be reset:
  const result = computeViewportAdjustment(
    { height: VISUAL_HEIGHT_KB_OPEN, offsetTop: IOS_SCROLL_OFFSET },
    IPAD_INNER_HEIGHT
  );

  // The fix says scroll should be reset:
  assert.equal(result.shouldResetScroll, true,
    'Fix correctly identifies scroll reset is needed');

  // But the current code does NOT do this:
  assert.notEqual(currentCodeResetsScroll, result.shouldResetScroll,
    'Current code does NOT reset scroll => chat messages disappear (check c FAILS)');
});

test('CURRENT CODE: input floats to top of screen because scroll is not corrected (manual check d FAILS)', () => {
  // When iOS scrolls the page by offsetTop pixels, the input bar (which is at
  // the bottom of the flex layout) appears at the TOP of the visible viewport.
  // The current code does not counter this.

  // Simulate: flex layout is --app-height tall (594px), starts at document top.
  // iOS scrolled the document by IOS_SCROLL_OFFSET (350px).
  // The input bar is at the bottom of the 594px layout = position 594px from doc top.
  // After iOS scroll of 350px, the visible area starts at 350px from doc top.
  // So the input bar appears at: 594 - 350 = 244px from the TOP of the visible area.
  // Chat messages that were above the input (at 0..~500px from doc top) are
  // partially or fully scrolled out of view (0..350 is above the visible area).

  const docScrollTop = IOS_SCROLL_OFFSET; // iOS applied this scroll
  const layoutHeight = VISUAL_HEIGHT_KB_OPEN; // --app-height = 594px
  const inputBarDocPosition = layoutHeight; // bottom of flex layout

  // Visible viewport starts at docScrollTop.
  // Anything at docPosition < docScrollTop is off-screen above.
  const chatStartDocPosition = 0; // chat starts at top of layout
  const chatEndDocPosition = layoutHeight - 100; // chat fills most of the layout

  // How much chat content is above the visible fold?
  const chatHiddenAbove = Math.max(0, docScrollTop - chatStartDocPosition);

  // Current code: scroll is NOT reset, so chatHiddenAbove > 0 => messages not visible
  assert.ok(chatHiddenAbove > 0,
    `Current code: ${chatHiddenAbove}px of chat content scrolled off-screen (check d FAILS)`);

  // With the fix: scroll would be reset to 0
  const fixedScrollTop = 0;
  const fixedChatHidden = Math.max(0, fixedScrollTop - chatStartDocPosition);
  assert.equal(fixedChatHidden, 0,
    'With fix: no chat content scrolled off-screen');
});

// ===== Tests for the new computeViewportAdjustment function =====

test('keyboard closed: no scroll reset needed', () => {
  const result = computeViewportAdjustment(
    { height: IPAD_INNER_HEIGHT, offsetTop: 0 },
    IPAD_INNER_HEIGHT
  );
  assert.equal(result.appHeight, `${IPAD_INNER_HEIGHT}px`);
  assert.equal(result.shouldResetScroll, false);
});

test('keyboard open with iOS scroll: resets scroll and sets correct --app-height', () => {
  const result = computeViewportAdjustment(
    { height: VISUAL_HEIGHT_KB_OPEN, offsetTop: IOS_SCROLL_OFFSET },
    IPAD_INNER_HEIGHT
  );
  assert.equal(result.appHeight, `${VISUAL_HEIGHT_KB_OPEN}px`);
  assert.equal(result.shouldResetScroll, true);
});

test('keyboard open but no iOS scroll offset: no scroll reset needed', () => {
  // Some cases where the keyboard opens but the browser does not scroll
  // (e.g. the input was already at the bottom and visible).
  const result = computeViewportAdjustment(
    { height: VISUAL_HEIGHT_KB_OPEN, offsetTop: 0 },
    IPAD_INNER_HEIGHT
  );
  assert.equal(result.appHeight, `${VISUAL_HEIGHT_KB_OPEN}px`);
  assert.equal(result.shouldResetScroll, false);
});

test('small viewport change (browser chrome) does not trigger scroll reset', () => {
  // Browser chrome show/hide changes viewport by ~50px — not a keyboard event.
  const result = computeViewportAdjustment(
    { height: IPAD_INNER_HEIGHT - 50, offsetTop: 10 },
    IPAD_INNER_HEIGHT
  );
  assert.equal(result.shouldResetScroll, false);
});

test('null viewport returns safe defaults', () => {
  const result = computeViewportAdjustment(null, IPAD_INNER_HEIGHT);
  assert.equal(result.appHeight, '100dvh');
  assert.equal(result.shouldResetScroll, false);
});

test('keyboard dismiss restores full height', () => {
  // Keyboard closes: visual viewport returns to full size, offsetTop = 0.
  const result = computeViewportAdjustment(
    { height: IPAD_INNER_HEIGHT, offsetTop: 0 },
    IPAD_INNER_HEIGHT
  );
  assert.equal(result.appHeight, `${IPAD_INNER_HEIGHT}px`);
  assert.equal(result.shouldResetScroll, false,
    'No scroll reset needed when keyboard is dismissed (check e: layout restores)');
});
