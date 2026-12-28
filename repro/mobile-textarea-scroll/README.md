# mobile-textarea-scroll repro (issue #391)

When you type in the chat textarea on mobile web, the page jumps up and down
quickly and the input flickers in and out of view. The regression came in with
the iPad keyboard fix in #389.

## Contents

- `instrument.js`: browser-side recorder. It wraps `window.scrollTo`,
  `window.scroll` and `scrollIntoView` and records the caller stack for each
  call. It also logs `visualViewport` `resize`/`scroll`, window `scroll`,
  `scrollingElement.scrollTop` and textarea focus/blur/input. As an option it
  emulates the iOS/iPadOS virtual keyboard, which desktop Chromium cannot
  produce. You can paste it into Safari Web Inspector on a real device to
  record the same log there.
- `capture.mjs`: builds the Go server and starts it on a free port with an
  isolated HOME and DB. It registers one hook session with a long fake
  transcript. Then, for each viewport profile, it focuses the textarea, types
  20 characters and writes `captures/<profile>.json` and
  `captures/summary.json`.
- `capture.test.mjs`: checks that no keyboard profile (phone, tablet portrait,
  tablet landscape) loops after the #391 fix and that desktop stays clean.

Run:

```bash
node repro/mobile-textarea-scroll/capture.mjs                 # regenerate captures
node --test repro/mobile-textarea-scroll/capture.test.mjs     # assert
```

Optional env vars: `PLAYWRIGHT_MODULE` (a path or URL to a playwright
`index.mjs`), `PLAYWRIGHT_CHROMIUM` (a browser executable), `CC_SERVER_BIN`
(skips `go build`).

## Profiles

| Profile | Viewport | Keyboard model |
|---|---|---|
| desktop | 1440x900 | none |
| phone / phone-keyboard | 390x844, iPhone UA, touch, isMobile | 336px |
| tablet-portrait(-keyboard) | 1024x1366, iPad UA, touch | 400px |
| tablet-landscape(-keyboard) | 1366x1024, iPad UA, touch | 420px |

## What the capture showed before the fix (app.js after #389)

| Profile | app scrollTo while typing | pan flips while typing | loop |
|---|---|---|---|
| desktop | 0 | 0 | no |
| phone (no keyboard) | 0 | 0 | no |
| phone-keyboard | 20 (one per keystroke) | 39 | **yes** |
| tablet-portrait-keyboard | 20 | 39 | **yes** |
| tablet-landscape-keyboard | 20 | 39 | **yes** |

After the #391 fix every profile reports 0 / 0 / no (see
`captures/summary.json`): `updateViewport` is coalesced per animation frame,
never calls `scrollTo` while a text input is focused, and never calls it on
phone layouts.

The event sequence for each keystroke on `phone-keyboard`:

```
input                       Safari re-applies its caret-reveal pan (offsetTop 0 -> 300)
vv:scroll                   visualViewport fires 'scroll'
call:scrollTo (0,0)         app.js updateViewport (app.js:376), because offsetTop > 0
kb-pan 0                    scrollTo resets the pan; the input drops behind the keyboard
vv:scroll                   ...and on the next keystroke the cycle starts again
```

The `scroll` listener that #389 added to `visualViewport`, together with the
unconditional `window.scrollTo(0, 0)` when `offsetTop > 0`, fights Safari's
own caret-reveal scroll on every keystroke. Both layouts hit it: on phones
(`html, body { overflow: clip }`) and on tablets the document itself never
scrolls (`scrollHeight == clientHeight`), so the only thing `scrollTo` can
undo is Safari's pan of the visual viewport.

## Limits of the emulation

Headless Chromium has no virtual keyboard. The keyboard model in
`instrument.js` copies three Safari reactions: it pans the visual viewport to
show the caret when the input gets focus, resets that pan on
`scrollTo(0, 0)`, and re-applies the pan on the next keystroke. app.js runs
unmodified, so the `scrollTo` calls in the capture really come from the app
(their stacks point at `app.js:376`). The pan amounts and timing are
approximations. To confirm on a real iPhone or iPad, record the same log with
`instrument.js` through Safari Web Inspector, leaving `window.__kbModel` unset.

Selecting a session auto-focuses the textarea. On the keyboard profiles the
emulated keyboard is therefore already open when `layoutBeforeTap` is
measured.
