import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import vm from 'node:vm';

// Issue #391: after the iPad keyboard fix (#389), typing into the chat
// textarea on a phone makes the page rapidly scroll up and down, in and out
// of focus.  Root cause: the visualViewport 'scroll' listener calls
// window.scrollTo(0, 0) whenever offsetTop > 0.  On iOS, focusing a textarea
// (and every keystroke that moves the caret) scrolls the visual viewport to
// keep the caret visible, which fires visualViewport 'scroll', which calls
// window.scrollTo(0, 0), which scrolls the visual viewport again and fires
// another 'scroll' event -- a feedback loop that fights the browser's
// caret-into-view behaviour.
//
// These tests execute the real viewport block from app.js init() against a
// simulated browser so the behaviour (not just the source text) is checked.

const dir = dirname(fileURLToPath(import.meta.url));
const appJs = readFileSync(join(dir, 'app.js'), 'utf8');

function extractViewportBlock() {
  const start = appJs.indexOf('// Virtual keyboard fix');
  const end = appJs.indexOf('// Detect Web Speech API support');
  assert.ok(start !== -1 && end > start, 'viewport block markers must exist in app.js init()');
  return appJs.slice(start, end);
}

// Build a fake browser. `layout` controls viewport geometry; scrollTo mimics
// iOS by synchronously resetting the visual viewport offset and dispatching a
// visualViewport 'scroll' event (as Safari does).
function makeBrowser({ innerWidth, innerHeight, vvHeight, vvOffsetTop, scrollTop, activeTag }) {
  const vvListeners = {};
  const winListeners = {};
  const docListeners = {};
  const stats = { scrollToCalls: [], depth: 0, maxDepth: 0, invocations: 0 };
  const timers = [];

  const wrap = (fn) => (...args) => {
    stats.depth++;
    stats.invocations++;
    stats.maxDepth = Math.max(stats.maxDepth, stats.depth);
    try {
      return fn(...args);
    } finally {
      stats.depth--;
    }
  };

  const visualViewport = {
    height: vvHeight,
    width: innerWidth,
    offsetTop: vvOffsetTop,
    addEventListener(type, fn) {
      (vvListeners[type] ||= []).push(wrap(fn));
    },
    removeEventListener() {},
    dispatch(type) {
      for (const fn of vvListeners[type] || []) fn({ type, target: visualViewport });
    },
  };

  const scrollingElement = { scrollTop };
  const root = {
    style: {
      props: {},
      setProperty(k, v) { this.props[k] = v; },
      removeProperty(k) { delete this.props[k]; },
    },
  };

  const window = {
    innerWidth,
    innerHeight,
    visualViewport,
    scrollTo(...args) {
      stats.scrollToCalls.push(args);
      // Guard against runaway loops so a failing test reports instead of hanging.
      if (stats.scrollToCalls.length > 50) return;
      scrollingElement.scrollTop = 0;
      visualViewport.offsetTop = 0;
      visualViewport.dispatch('scroll');
    },
    addEventListener(type, fn) {
      (winListeners[type] ||= []).push(fn);
    },
    matchMedia(q) {
      const m = /max-width:\s*(\d+)px/.exec(q);
      return { matches: m ? innerWidth <= Number(m[1]) : false, addEventListener() {} };
    },
    requestAnimationFrame(fn) { timers.push(fn); return timers.length; },
    cancelAnimationFrame() {},
  };

  const document = {
    documentElement: root,
    scrollingElement,
    activeElement: activeTag ? { tagName: activeTag } : { tagName: 'BODY' },
    addEventListener(type, fn) {
      (docListeners[type] ||= []).push(fn);
    },
  };

  const context = vm.createContext({
    window,
    document,
    navigator: { userAgent: 'test' },
    setTimeout: (fn) => { timers.push(fn); return timers.length; },
    clearTimeout() {},
    requestAnimationFrame: window.requestAnimationFrame,
    cancelAnimationFrame() {},
    Math,
    console,
  });
  // The block lives inside an Alpine method, so `this` refers to the component.
  const component = { updateJumpToBottom() {} };
  context.__component = component;
  vm.runInContext(
    `(function () {\n${extractViewportBlock()}\n}).call(__component);`,
    context,
  );

  const flushTimers = () => {
    for (let i = 0; i < 20 && timers.length; i++) {
      const batch = timers.splice(0);
      for (const fn of batch) fn();
    }
  };
  flushTimers();
  // Only count activity caused by the event under test, not initial setup.
  stats.scrollToCalls.length = 0;
  stats.maxDepth = 0;
  stats.invocations = 0;

  const dispatchDoc = (type, target) => {
    for (const fn of docListeners[type] || []) fn({ type, target });
  };

  return { window, document, visualViewport, stats, root, flushTimers, dispatchDoc };
}

test('phone: visualViewport scroll while typing in a focused textarea does not call window.scrollTo(0, 0)', () => {
  // iPhone-sized layout with keyboard open; iOS has scrolled the visual
  // viewport down to keep the caret visible.
  const b = makeBrowser({
    innerWidth: 390,
    innerHeight: 844,
    vvHeight: 500,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: 'TEXTAREA',
  });

  // Keystroke moves the caret; Safari scrolls the visual viewport.
  b.visualViewport.offsetTop = 120;
  b.visualViewport.dispatch('scroll');
  b.flushTimers();

  const resets = b.stats.scrollToCalls.filter(
    (args) => args[0] === 0 && (args[1] === 0 || args[1] === undefined),
  );
  assert.equal(
    resets.length,
    0,
    `handler must not force window.scrollTo(0, 0) on a phone while a textarea is focused ` +
    `(called ${b.stats.scrollToCalls.length} time(s)); doing so fights iOS caret scrolling ` +
    `and causes the rapid up/down jitter from issue #391`,
  );
});

test('phone: visualViewport scroll handler does not re-enter itself', () => {
  const b = makeBrowser({
    innerWidth: 390,
    innerHeight: 844,
    vvHeight: 500,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: 'TEXTAREA',
  });

  b.visualViewport.offsetTop = 120;
  b.visualViewport.dispatch('scroll');
  b.flushTimers();

  assert.equal(
    b.stats.maxDepth,
    1,
    'viewport handler must not trigger a nested visualViewport scroll event that re-enters it ' +
    '(feedback loop between scrollTo and the scroll listener)',
  );
  assert.ok(
    b.stats.invocations <= 2,
    `a single visualViewport scroll must not cascade into repeated handler runs ` +
    `(ran ${b.stats.invocations} times)`,
  );
});

test('phone: keyboard height is still tracked via --app-height', () => {
  const b = makeBrowser({
    innerWidth: 390,
    innerHeight: 844,
    vvHeight: 500,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: 'TEXTAREA',
  });
  b.visualViewport.dispatch('resize');
  b.flushTimers();
  assert.equal(b.root.style.props['--app-height'], '500px');
});

test('desktop: no keyboard, no scroll reset and no --app-height override', () => {
  const b = makeBrowser({
    innerWidth: 1440,
    innerHeight: 900,
    vvHeight: 900,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: null,
  });
  b.visualViewport.dispatch('resize');
  b.flushTimers();
  assert.equal(b.stats.scrollToCalls.length, 0);
  assert.equal(b.root.style.props['--app-height'], undefined);
});

test('tablet: typing in a focused textarea does not call window.scrollTo(0, 0)', () => {
  // iPad portrait, docked keyboard open, Safari panned to reveal the caret.
  const b = makeBrowser({
    innerWidth: 1024,
    innerHeight: 1366,
    vvHeight: 966,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: 'TEXTAREA',
  });
  b.visualViewport.offsetTop = 120;
  b.visualViewport.dispatch('scroll');
  b.flushTimers();
  assert.equal(b.stats.scrollToCalls.length, 0);
  assert.equal(b.stats.maxDepth, 1);
  assert.equal(b.root.style.props['--app-height'], '966px');
});

test('tablet: leftover pan is cleared once no text input is focused (#389 gap fix)', () => {
  const b = makeBrowser({
    innerWidth: 1024,
    innerHeight: 1366,
    vvHeight: 1366,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: null,
  });
  b.visualViewport.offsetTop = 200;
  b.visualViewport.dispatch('scroll');
  b.flushTimers();
  assert.equal(b.stats.scrollToCalls.length, 1);
  assert.deepEqual(b.stats.scrollToCalls[0], [0, 0]);
  assert.equal(b.stats.maxDepth, 1, 'the scroll event caused by scrollTo must not re-enter the handler');
});

test('phone: bursts of viewport events coalesce into one update per frame', () => {
  const b = makeBrowser({
    innerWidth: 390,
    innerHeight: 844,
    vvHeight: 844,
    vvOffsetTop: 0,
    scrollTop: 0,
    activeTag: 'TEXTAREA',
  });
  b.visualViewport.height = 600;
  b.visualViewport.dispatch('resize');
  b.visualViewport.height = 508;
  b.visualViewport.dispatch('resize');
  b.visualViewport.dispatch('scroll');
  // Nothing written until the frame runs, then only the latest value.
  assert.equal(b.root.style.props['--app-height'], undefined);
  b.flushTimers();
  assert.equal(b.root.style.props['--app-height'], '508px');
});

// Issue #388/#389 regression guard: the #391 fix must not undo the iPad gap
// fix.  On a tablet (container layout) with the docked keyboard open and the
// chat textarea focused, iPadOS can scroll the *document* (layout viewport)
// behind the keyboard.  Because .dashboard is sized to --app-height and
// overflow: hidden, any document scroll pushes the UI up and leaves an empty
// gap below it.  That document scroll must still be reset even while the
// textarea is focused -- only the visual-viewport caret pan (offsetTop) is
// left alone, which the "tablet: typing in a focused textarea" test covers.
function gapBelowUi(b) {
  // Document coords: the UI occupies [0, appHeight]; the visible region is
  // [scrollTop + offsetTop, scrollTop + offsetTop + vvHeight].
  const appHeight = parseFloat(b.root.style.props['--app-height'] ?? String(b.window.innerHeight));
  const visibleTop = b.document.scrollingElement.scrollTop + b.visualViewport.offsetTop;
  const visibleBottom = visibleTop + b.visualViewport.height;
  return Math.max(0, visibleTop) + Math.max(0, visibleBottom - appHeight);
}

for (const [name, geom] of [
  ['portrait', { innerWidth: 1024, innerHeight: 1366, vvHeight: 966 }],
  ['landscape', { innerWidth: 1366, innerHeight: 1024, vvHeight: 626 }],
]) {
  test(`tablet ${name}: keyboard open resets unwanted document scroll and leaves no gap (#388/#389)`, () => {
    const b = makeBrowser({ ...geom, vvOffsetTop: 0, scrollTop: 0, activeTag: 'TEXTAREA' });

    // iPadOS scrolls the document behind the keyboard after focus.
    b.document.scrollingElement.scrollTop = 400;
    b.visualViewport.dispatch('scroll');
    b.flushTimers();

    assert.equal(
      b.document.scrollingElement.scrollTop,
      0,
      'document scroll on a tablet with the keyboard open must be reset, otherwise the UI is ' +
      'pushed up behind the keyboard (#388)',
    );
    assert.equal(b.root.style.props['--app-height'], `${geom.vvHeight}px`);
    assert.equal(gapBelowUi(b), 0, 'no empty gap may remain above or below the UI');
    assert.ok(b.stats.scrollToCalls.length <= 1, `reset must happen once, not loop (${b.stats.scrollToCalls.length} calls)`);
    assert.equal(b.stats.maxDepth, 1, 'the reset must not re-enter the viewport handler');
  });
}

// Review round 1 (#392): isTextInput covers INPUT and contentEditable too,
// and the blur path clears the leftover pan on a tablet once the keyboard
// is dismissed.
for (const [label, el] of [
  ['INPUT', { tagName: 'INPUT' }],
  ['contentEditable', { tagName: 'DIV', isContentEditable: true }],
]) {
  test(`tablet: caret pan is left alone while a focused ${label} is edited`, () => {
    const b = makeBrowser({ innerWidth: 1024, innerHeight: 1366, vvHeight: 966, vvOffsetTop: 0, scrollTop: 0, activeTag: null });
    b.document.activeElement = el;
    b.visualViewport.offsetTop = 120;
    b.visualViewport.dispatch('scroll');
    b.flushTimers();
    assert.equal(b.stats.scrollToCalls.length, 0);
  });
}

test('tablet: blurring the textarea clears the leftover pan once the keyboard closes', () => {
  const b = makeBrowser({ innerWidth: 1024, innerHeight: 1366, vvHeight: 966, vvOffsetTop: 0, scrollTop: 0, activeTag: 'TEXTAREA' });
  const ta = b.document.activeElement;
  b.visualViewport.offsetTop = 120;
  b.visualViewport.dispatch('scroll');
  b.flushTimers();
  assert.equal(b.stats.scrollToCalls.length, 0, 'no reset while the textarea is focused');

  // Keyboard dismissed: focus leaves the textarea, Safari has not yet fired
  // its delayed visualViewport resize, the pan is still there.
  b.document.activeElement = { tagName: 'BODY' };
  b.visualViewport.height = 1366;
  b.dispatchDoc('blur', ta);
  b.flushTimers();
  assert.deepEqual(b.stats.scrollToCalls, [[0, 0]]);
  assert.equal(b.root.style.props['--app-height'], undefined);
});

test('phone: blurring the textarea never forces a scroll reset', () => {
  const b = makeBrowser({ innerWidth: 390, innerHeight: 844, vvHeight: 500, vvOffsetTop: 120, scrollTop: 0, activeTag: 'TEXTAREA' });
  const ta = b.document.activeElement;
  b.document.activeElement = { tagName: 'BODY' };
  b.dispatchDoc('blur', ta);
  b.flushTimers();
  assert.equal(b.stats.scrollToCalls.length, 0);
});
