# shortcut-picker-double-click repro (issue #399)

On desktop the shortcut (emoji) picker overflows its 320px `max-height`, shows
a scrollbar, and the user reports that a tile needs two clicks to send.

- `capture.mjs` starts the Go server (reusing `startServer` from
  `repro/mobile-textarea-scroll`), injects 36 shortcuts through a
  `/api/settings` route, and at 1280x800 focuses the prompt textarea, opens the
  picker and clicks tile 0 once with a real mouse down/up. It records the
  popup rect, `scrollTop` and the event target at pointerdown, mousedown,
  mouseup and click, plus focus changes and the `/instruct` POSTs.
  Classic (always-visible) scrollbars are on by default: Playwright's
  `--hide-scrollbars` flag is dropped for Chromium.
- `no-scroll.test.mjs` opens the picker at 1280x800 with ~30 (32) shortcuts and
  asserts `.shortcut-picker-popup` `scrollHeight <= clientHeight`. It is red
  against the pre-fix CSS (`SHORTCUT_PICKER_REF=772c204^` builds the server
  from that ref: `scrollHeight 324 > clientHeight 318`) and green after it.
- `capture.test.mjs` asserts one click sends the prompt and closes the picker,
  that the popup does not move between mousedown and mouseup, and that the
  picker shows every tile without scrolling.

```bash
node repro/shortcut-picker-double-click/capture.mjs            # print capture JSON (Chromium)
node repro/shortcut-picker-double-click/capture.mjs --webkit   # WebKit (PLAYWRIGHT_WEBKIT=<pw_run.sh> if the bundled build is missing)
node --test repro/shortcut-picker-double-click/capture.test.mjs
node --test repro/shortcut-picker-double-click/no-scroll.test.mjs
SHORTCUT_PICKER_REF='772c204^' node --test repro/shortcut-picker-double-click/no-scroll.test.mjs   # red: pre-fix CSS
```

## Findings (before the fix)

Headless Chromium and WebKit (classic and overlay scrollbars, 30 and 36
tiles) did not reproduce the two-click failure: the popup rect and scrollTop
were identical at mousedown and mouseup, all of pointerdown, mouseup and
click targeted tile 0, the prompt was sent and the picker closed. So a layout
shift between mousedown and mouseup is not confirmed in headless browsers.

What does reproduce is the overflow: 36 tiles in 6 columns give
`scrollHeight 324 > clientHeight 318`, so the picker scrolls. The CSS has two
stable layouts at the popup's ~374px width with 30 tiles: 6 columns with no
scrollbar (272px tall), or 5 columns with a 15px classic scrollbar (324px >
320px, as in the user's screenshot). A grid that fits every tile without
scrolling removes both the scrolling and that reflow.

## Root cause of the two-click failure (confirmed)

The desktop `.shortcut-picker-item:active` rule applied `transform: scale(0.95)`
with a 0.1s transition. A press held past the transition shrinks the tile, so
a pointer near the tile's edge is no longer over it at mouseup: mouseup hits
the popup, the click is retargeted to the popup (the common ancestor), and
`sendShortcut` never runs. The `--edge` capture in `capture.test.mjs` (click
1px inside the right edge, 250ms press) reproduced it in headless Chromium
(`click target popup`, nothing sent). Fix: no `:active` transform on desktop
or under `(pointer: fine)`; touch keeps its press feedback.

## Verification matrix (`verify.test.mjs`)

`verify.mjs` runs desktop 1280x800 and 1024x768 plus phone 390x844, each in
light and dark mode, with 32 tiles (30 send/shell, 2 insert). Per cell it
asserts: every tile shows without an inner scrollbar and is hit at its centre
(not clipped by the chat column's `overflow: hidden` or covered by a panel),
the popup follows the colour scheme, desktop has no backdrop and more than 6
columns, the phone bottom sheet is docked full-width over a full-screen
backdrop that dismisses it, an insert tile fills the prompt and keeps the
picker open, and one click/tap on a send tile sends it and closes the picker.
Screenshots land in `SHORTCUT_PICKER_SHOTS` (committed copies:
`docs/evidence/issue-399/`).

The centre hit test caught a clipping bug at 1024x768: the Files panel
narrows the chat column to 476px, and a popup sized from `100vw` minus the
sidebar (716px) lost its last four columns, including the insert tiles. The
popup now sizes from `.instruction-bar` as a query container
(`width: min(720px, 100cqw)`).

```bash
node --test repro/shortcut-picker-double-click/verify.test.mjs
SHORTCUT_PICKER_REF='772c204^' node --test repro/shortcut-picker-double-click/verify.test.mjs   # red: pre-fix CSS
```
