// Browser-side instrumentation for issue #391 (mobile textarea scroll loop).
//
// Injected before any page script runs (Playwright addInitScript, or pasted
// into Safari Web Inspector on a real device before reloading). It records:
//   - every window.scrollTo / window.scroll / scrollIntoView call, with the
//     caller stack, so app-initiated scrolls can be told apart from browser ones
//   - visualViewport 'resize' and 'scroll' events (height, offsetTop, pageTop)
//   - window 'scroll' events and document.scrollingElement.scrollTop samples
//   - focus / blur / input on textareas
//   - periodic 'sample' entries (scrollTop, visual viewport pan,
//     document.activeElement) between __startSampling() and __stopSampling()
//
// Optionally (window.__kbModel set before load) it emulates the iOS/iPadOS
// virtual keyboard, which desktop Chromium cannot produce on its own:
//   - on textarea focus the visual viewport shrinks by `height` px and Safari
//     pans it (offsetTop > 0) so the caret sits above the keyboard, firing
//     visualViewport 'scroll' + 'resize'
//   - window.scrollTo(0, 0) while panned resets the pan (offsetTop -> 0),
//     which is what iOS does when the document itself cannot scroll
//     (html/body are overflow: clip on phones), firing visualViewport 'scroll'
//   - on every keystroke Safari re-applies its caret-reveal pan if something
//     undid it, firing visualViewport 'scroll' again
// The model only reproduces Safari's *reactions*; the app's own handler code
// runs unmodified, so any feedback loop in the capture comes from app.js.
(function () {
  if (window.__scrollLog) return;
  const log = [];
  const t0 = performance.now();
  const se = () => document.scrollingElement || document.documentElement;
  const rec = (type, extra) => {
    const vv = window.visualViewport;
    log.push(Object.assign({
      t: Math.round(performance.now() - t0),
      type,
      scrollTop: se() ? se().scrollTop : 0,
      vvHeight: vv ? Math.round(vv.height) : null,
      vvOffsetTop: vv ? Math.round(vv.offsetTop) : null,
      appHeight: document.documentElement.style.getPropertyValue('--app-height') || null,
      focused: document.activeElement ? document.activeElement.tagName : null,
    }, extra || {}));
  };
  const callerOf = () => {
    const stack = (new Error().stack || '').split('\n').slice(3, 6)
      .map((s) => s.trim()).join(' | ');
    return stack;
  };
  window.__scrollLog = log;
  window.__scrollRec = rec;

  // Periodic samples of scrollingElement.scrollTop, the visual viewport pan
  // and document.activeElement, so oscillation and focus loss show up even
  // when no event fires for them. Started/stopped by the capture driver.
  let sampler = null;
  window.__startSampling = (ms) => {
    if (sampler) return;
    sampler = setInterval(() => {
      const ae = document.activeElement;
      // Textarea rect in layout-viewport coordinates, so the summary can
      // check it sits inside the visible region [vvOffsetTop, vvOffsetTop + vvHeight].
      const ta = document.querySelector('textarea[x-ref="promptInput"]');
      const r = ta ? ta.getBoundingClientRect() : null;
      rec('sample', {
        activeElement: ae ? (ae.getAttribute('x-ref') || ae.tagName) : null,
        taTop: r ? Math.round(r.top) : null,
        taBottom: r ? Math.round(r.bottom) : null,
      });
    }, ms || 20);
  };
  window.__stopSampling = () => { clearInterval(sampler); sampler = null; };

  // ---- optional keyboard model ---------------------------------------
  const model = window.__kbModel || null;
  const kb = { open: false, height: model ? model.height : 0, offsetTop: 0, panTarget: 0 };
  window.__kb = kb;
  const vv = window.visualViewport;
  if (model && vv) {
    // Shadow the prototype getters on the instance so app.js reads the
    // emulated keyboard geometry.
    Object.defineProperty(vv, 'height', {
      configurable: true,
      get: () => window.innerHeight - (kb.open ? kb.height : 0),
    });
    Object.defineProperty(vv, 'offsetTop', { configurable: true, get: () => kb.offsetTop });
    Object.defineProperty(vv, 'pageTop', {
      configurable: true,
      get: () => kb.offsetTop + se().scrollTop,
    });
  }
  // Safari pans the visual viewport in the UI process and the page only
  // hears about it (visualViewport 'scroll'/'resize') about a frame later, so
  // the pan is on screen before any app handler can react. Dispatching the
  // event synchronously would let a handler undo the pan before anything
  // could observe it.
  const fireVV = (type) => { if (vv) setTimeout(() => vv.dispatchEvent(new Event(type)), 16); };
  const setPan = (px, why) => {
    const next = Math.max(0, Math.min(kb.height, Math.round(px)));
    if (next === kb.offsetTop) return false;
    kb.offsetTop = next;
    rec('kb-pan', { why, offsetTop: next });
    fireVV('scroll');
    return true;
  };
  const caretPan = (ta) => {
    // Pan needed so the textarea's bottom edge clears the keyboard.
    const r = ta.getBoundingClientRect();
    return r.bottom + 8 - (window.innerHeight - kb.height);
  };

  // ---- scroll API wrappers ------------------------------------------
  const origScrollTo = window.scrollTo.bind(window);
  const wrapScroll = (name) => function (...args) {
    const x = typeof args[0] === 'object' && args[0] ? args[0].left : args[0];
    const y = typeof args[0] === 'object' && args[0] ? args[0].top : args[1];
    rec('call:' + name, { x, y, caller: callerOf() });
    origScrollTo(...args);
    if (model && kb.open && (y === 0 || y === undefined) && kb.offsetTop > 0) {
      setPan(0, name + '(0,0) resets visual viewport pan');
    }
  };
  window.scrollTo = wrapScroll('scrollTo');
  window.scroll = wrapScroll('scroll');
  const origSIV = Element.prototype.scrollIntoView;
  Element.prototype.scrollIntoView = function (...args) {
    rec('call:scrollIntoView', { target: this.id || this.tagName, caller: callerOf() });
    return origSIV.apply(this, args);
  };

  // ---- passive observers --------------------------------------------
  if (vv) {
    // Registered before app.js runs, so these fire before the app handler.
    vv.addEventListener('resize', () => rec('vv:resize'));
    vv.addEventListener('scroll', () => rec('vv:scroll'));
  }
  window.addEventListener('scroll', () => rec('window:scroll'), { passive: true });
  document.addEventListener('focusin', (e) => {
    if (e.target.tagName !== 'TEXTAREA') return;
    rec('focus', { target: e.target.getAttribute('x-ref') || e.target.tagName });
    if (model && vv && !kb.open) {
      // Safari: pan first (computed against the pre-keyboard layout), then
      // report the smaller visual viewport.
      kb.open = true;
      kb.panTarget = Math.max(0, caretPan(e.target));
      rec('kb-open', { height: kb.height, panTarget: kb.panTarget });
      setPan(kb.panTarget, 'reveal caret on focus');
      fireVV('resize');
    }
  }, true);
  document.addEventListener('focusout', (e) => {
    if (e.target.tagName !== 'TEXTAREA') return;
    rec('blur');
    if (model && kb.open) {
      kb.open = false;
      kb.offsetTop = 0;
      rec('kb-close');
      fireVV('resize');
      fireVV('scroll');
    }
  }, true);
  document.addEventListener('input', (e) => {
    if (e.target.tagName !== 'TEXTAREA') return;
    rec('input', { len: e.target.value.length });
    if (model && kb.open && kb.offsetTop !== kb.panTarget) {
      // Safari keeps the caret where it put it: a keystroke after the pan
      // was undone re-applies it.
      setPan(kb.panTarget, 're-reveal caret on keystroke');
    }
  }, true);
})();
