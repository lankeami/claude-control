/**
 * iPad keyboard viewport fix — prevents the page from scrolling the input
 * to the top of the screen when the virtual keyboard opens on iPad Safari.
 *
 * iOS Safari's virtual keyboard triggers a visual viewport resize, but also
 * scrolls the focused element to the top of the visible area, pushing chat
 * messages out of view. This module:
 *
 * 1. Detects when the keyboard opens (visualViewport shrinks significantly)
 * 2. Resets document scroll to 0 so the flex layout stays in place
 * 3. Sets --app-height to the visual viewport height so the dashboard
 *    shrinks to fit the remaining space above the keyboard
 *
 * Exported for testability.
 */

/**
 * Compute the CSS custom property values and scroll correction needed
 * when the visual viewport changes (keyboard open/close on iOS).
 *
 * @param {object} viewport - { height, offsetTop } from window.visualViewport
 * @param {number} windowInnerHeight - window.innerHeight (layout viewport)
 * @returns {{ appHeight: string, shouldResetScroll: boolean }}
 */
export function computeViewportAdjustment(viewport, windowInnerHeight) {
  if (!viewport || typeof viewport.height !== 'number') {
    return { appHeight: '100dvh', shouldResetScroll: false };
  }

  const appHeight = `${viewport.height}px`;

  // The keyboard is considered open when the visual viewport is noticeably
  // smaller than the layout viewport (window.innerHeight).  A threshold of
  // 100px avoids false positives from browser chrome changes.
  const keyboardOpen = (windowInnerHeight - viewport.height) > 100;

  // When the keyboard is open, iOS Safari may set offsetTop > 0 to scroll
  // the focused element into view.  We need to undo that scroll so the
  // flex layout (which is sized by --app-height) renders at the top of the
  // actual screen, keeping chat messages visible above the input bar.
  const shouldResetScroll = keyboardOpen && viewport.offsetTop > 0;

  return { appHeight, shouldResetScroll };
}

/**
 * Install the visual-viewport listeners that keep the layout correct when
 * the iPad/iOS virtual keyboard opens.  Returns a teardown function.
 *
 * @param {Window} win - the window object (injectable for testing)
 * @returns {() => void} teardown
 */
export function installKeyboardViewportFix(win) {
  if (!win?.visualViewport) return () => {};

  const vv = win.visualViewport;

  const handler = () => {
    const { appHeight, shouldResetScroll } = computeViewportAdjustment(
      { height: vv.height, offsetTop: vv.offsetTop },
      win.innerHeight
    );
    win.document.documentElement.style.setProperty('--app-height', appHeight);

    if (shouldResetScroll) {
      // Reset the document scroll that iOS applied — the flex layout
      // already accounts for the smaller viewport via --app-height.
      win.scrollTo(0, 0);
    }
  };

  vv.addEventListener('resize', handler);
  vv.addEventListener('scroll', handler);
  handler(); // set initial value

  return () => {
    vv.removeEventListener('resize', handler);
    vv.removeEventListener('scroll', handler);
  };
}
