# Why virtual keyboard + textarea scrolling is hard

This doc covers the chat input (the `<textarea>` at the bottom of the web UI)
and what happens when an on-screen keyboard opens over it. This behaviour has
regressed more than once: #389 fixed iPad and broke phones (#391). Read this
before you change the viewport code in `server/web/static/app.js` (the
`visualViewport` block in `init()`), the `interactive-widget` viewport meta tag
in `server/web/static/index.html`, or the `--app-height` /
`--viewport-offset-top` CSS variables.

The short version: there is no single standard for what a browser does when a
keyboard opens. Each engine resizes something different and fires different
events. It also scrolls the page on its own. Any JavaScript that reacts by
changing layout or scroll position can end up fighting the browser, and you
can't see that fight in a desktop emulator.

## 1. Two viewports, not one

Mobile browsers have two viewports:

- The **layout viewport** is the box that CSS lays out against. `100vh`,
  `position: fixed`, `window.innerHeight` and `document.scrollingElement`
  all refer to it.
- The **visual viewport** is the part of the page the user can actually see
  right now. Pinch-zoom shrinks it, and on some browsers the keyboard does
  too. `window.visualViewport` exposes it: `height`, `width`, `offsetTop`,
  `offsetLeft`, `scale`, plus `resize` and `scroll` events.

When a keyboard opens, a browser can do one of these:

1. Shrink the **layout** viewport, which reflows the page so it fits above the
   keyboard.
2. Leave the layout viewport alone and shrink only the **visual** viewport.
   The keyboard then covers the bottom of the page, and the browser pans the
   visual viewport (`offsetTop > 0`) so the focused field stays visible.
3. Do neither, and draw the keyboard over the page.

Which one you get depends on the browser, the OS version, the viewport meta
tag, and whether the keyboard is docked or floating.

## 2. `visualViewport` resize/scroll semantics differ per browser

- `resize` fires when the visual viewport's size changes (keyboard open or
  close, pinch-zoom, rotation, the URL bar collapsing).
- `scroll` fires when the visual viewport *pans* inside the layout viewport
  (its `offsetTop` / `offsetLeft` change), with no change in size.

Engines differ in which of these fire for a keyboard, in what order, and how
often:

- **iOS Safari** usually fires `resize` (the height shrinks) and then one or
  more `scroll` events as it pans to keep the caret visible. While the user
  types and the textarea grows or the caret moves to a new line, it can keep
  firing `scroll`. The events can also arrive late: it is common for
  `resize` to lag the keyboard animation, and on close it can arrive well
  after `blur`.
- **Android Chrome** (from version 108, with the default `resizes-content`
  behaviour) shrinks the layout viewport. `window.innerHeight` and
  `visualViewport.height` both drop and `offsetTop` normally stays at 0, so
  there is little or no visual-viewport `scroll`.
- **Desktop browsers** have no virtual keyboard. `visualViewport` changes only
  on zoom and window resize, so any code path that only runs for a keyboard
  never runs on desktop.

Code that assumes "`resize` means keyboard" or "`offsetTop > 0` means the page
went wrong" is right on one engine and wrong on another.

## 3. iOS Safari ignores `interactive-widget`

`index.html` declares
`<meta name="viewport" content="..., interactive-widget=resizes-content">`.
That tells the browser to shrink the layout viewport when the keyboard opens,
which is the behaviour you want: the page reflows, `100dvh` gets smaller, and
the input stays above the keyboard with no JavaScript at all.

- Android Chrome honours it.
- iOS Safari, and every iOS browser, since they all have to use WebKit, ignores
  it. iOS keeps the layout viewport at full height, shrinks only the visual
  viewport, and pans.

So on iOS the CSS-only approach is not enough. The page keeps its full height,
and the keyboard covers the bottom of it, which is where the chat input is.
That is the only reason the JavaScript fallback exists: it copies
`visualViewport.height` into `--app-height` so the app shell shrinks to the
visible area.

## 4. Android Chrome resizes the layout viewport

Because Android already shrinks the layout viewport, the JS fallback is mostly
a no-op there. `visualViewport.height` roughly equals `innerHeight`, so the
"keyboard dismissed" branch runs and removes `--app-height`. That is the
intended result. The risk is code that treats Android like iOS, for example by
setting `--app-height` from a stale `visualViewport.height` measured before
the layout reflow finished, which shrinks the page twice.

## 5. iPadOS: desktop-class UA, floating and split keyboards

iPads add more problems:

- **Desktop-class user agent.** iPadOS Safari reports itself as desktop macOS
  Safari by default. UA sniffing can't separate "iPad" from "Mac", and
  `navigator.platform` reports `MacIntel`. The one useful signal is
  `navigator.maxTouchPoints > 1`. Width media queries don't help either,
  because an iPad in landscape is wider than the 768px "mobile" breakpoint.
- **Docked keyboard.** It behaves like iPhone (visual viewport shrinks and
  pans). Because the iPad layout is not the phone layout, the pan can leave a
  visible empty band above the UI. #389 tried to fix that by scrolling back to
  the top.
- **Floating keyboard** (the small, draggable one) and **split keyboard**
  (older iPadOS) take up little or no space at the bottom. `visualViewport`
  may not shrink at all, or may shrink by a value that doesn't match what the
  keyboard covers. Code that waits for "the height shrank" never fires, and
  code that subtracts a keyboard height gets the wrong number.
- **Hardware keyboard / Stage Manager / Slide Over.** With a Magic Keyboard
  attached, no on-screen keyboard appears except a small shortcut bar. In
  windowed modes, `innerHeight` changes for reasons unrelated to any keyboard.

## 6. Focus-triggered `scrollIntoView`

When an input or textarea gets focus, every mobile browser runs its own
scroll-into-view step so the caret is visible. It does this again when the
caret moves, for example when a new line wraps in a growing textarea. You
can't turn it off. `focus({ preventScroll: true })` only affects the first
programmatic focus, not taps and not caret moves.

On iOS this step pans the **visual viewport** (`offsetTop` grows and a
`visualViewport` `scroll` event fires) and may also scroll the document. Any
handler that undoes that scroll is undoing what the browser just did on
purpose, and the browser will do it again on the next caret move.

## 7. Resize/scroll feedback loops

This is the failure mode behind #391 ("the text area rapidly scrolls up and
down in and out of focus").

The handler added in #389 runs on both `visualViewport` `resize` and
`scroll`. In one pass it:

1. writes `--app-height`, which changes layout, and
2. calls `window.scrollTo(0, 0)` whenever `visualViewport.offsetTop > 0` or the
   document is scrolled.

On an iPhone the sequence becomes:

1. The user taps the textarea, and iOS pans the visual viewport to show the
   caret (`offsetTop > 0`, `scroll` fires).
2. The handler calls `scrollTo(0, 0)` and rewrites `--app-height`.
3. The caret is now off-screen or the layout has moved, so iOS runs
   scroll-into-view again (`offsetTop > 0`, `scroll` fires).
4. Back to step 2. Every keystroke that moves the caret restarts the loop.

The result is the page bouncing up and down. Focus can be lost when the
scroll moves the textarea out from under the user's finger. The same
pattern shows up whenever JavaScript **writes layout or scroll position from
inside a viewport event that its own write can trigger**. Rules of thumb:

- Never call `scrollTo` from a `visualViewport` `scroll` handler unless you
  can prove the browser won't pan again in response.
- Debounce or coalesce writes with `requestAnimationFrame`, and only write when
  the value actually changed. Writing the same `--app-height` still costs a
  layout pass and can still nudge `offsetTop`.
- Prefer CSS (`100dvh`, `interactive-widget`, `env(keyboard-inset-height)`
  where supported) over JavaScript. Use JavaScript only for the specific
  platform that needs it.
- Gate platform-specific fixes narrowly. A fix for a docked iPad keyboard
  should not run on an iPhone.

## 8. Why emulation can't reproduce a real keyboard

Chrome DevTools device mode, Playwright `devices[...]`, and Safari's
Responsive Design Mode change the viewport size, DPR, UA string and touch
flags. None of them:

- open an on-screen keyboard,
- shrink the visual viewport the way the keyboard does,
- run the OS's focus scroll-into-view logic,
- reproduce iOS's event timing, its ignoring of `interactive-widget`, or
  floating and split keyboards.

A Playwright test that resizes the viewport to an iPhone size and focuses the
textarea will pass even while the real phone bounces. Automated tests can
check the *logic* (for example, "the handler never calls `scrollTo` while the
textarea is focused on a phone-class device"), but **only a real device, or
the iOS Simulator / Android Emulator with the software keyboard turned on,
shows the real behaviour.** In the iOS Simulator, Hardware > Keyboard >
Toggle Software Keyboard has to be enabled, or no keyboard appears.

## 9. Testing matrix

Run every change to the viewport or keyboard code against all of these. Use
real devices or simulators with the software keyboard on, not DevTools
emulation alone.

| Surface | Device / browser | Keyboard | Check |
|---|---|---|---|
| Desktop web | Chrome, Safari, Firefox on macOS/Windows | Physical | Typing doesn't move the page. Resizing the window and browser zoom still lay out correctly. No `--app-height` left on `<html>`. |
| Mobile web | iPhone Safari (current and previous iOS) | On-screen | Tap input: the input stays visible above the keyboard with no bouncing. Type several lines: still no bouncing. Dismiss: the layout goes back to full height. |
| Mobile web | Android Chrome | On-screen (Gboard) | Same as iPhone. Check the page isn't shrunk twice (no gap above the keyboard). |
| Tablet web | iPad Safari, portrait and landscape | Docked on-screen | No empty band above the UI. Input visible. No bouncing while typing. |
| Tablet web | iPad Safari | Floating keyboard | Layout doesn't collapse or jump. Input still reachable. |
| Tablet web | iPad Safari | Hardware (Magic Keyboard) | Behaves like desktop: no layout change on focus. |
| Tablet web | iPad Safari | Rotate while keyboard open | Layout recalculates. No stale height. |
| Tablet web | Android tablet Chrome | On-screen | Same as Android phone. |

For each row, capture: whether the input stays visible, whether the page
oscillates while typing, the value of `--app-height` on `<html>` during and
after typing, and `visualViewport.offsetTop` during typing. Safari Web
Inspector on a tethered device, or `chrome://inspect` for Android, shows these
values live.
