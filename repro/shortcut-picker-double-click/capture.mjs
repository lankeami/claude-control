// Issue #399: Playwright repro of the desktop shortcut picker needing two
// clicks to send a shortcut.
//
//   node repro/shortcut-picker-double-click/capture.mjs   # prints the capture as JSON
//
// Starts the Go server (same harness as repro/mobile-textarea-scroll), injects
// a full set of shortcuts (enough to overflow the picker like the reported
// screenshot), then at 1280x800: focuses the prompt textarea, opens the
// picker, and clicks one send-mode tile once with a real mouse down/up pair.
// It records the popup's bounding rect and scrollTop at pointerdown,
// mousedown, mouseup and click, the target of each event, focus changes, DOM
// mutations inside the popup, and whether the click sent the prompt.
import { pathToFileURL } from 'node:url';
import { loadPlaywright, startServer, getLaunchOptions } from '../mobile-textarea-scroll/capture.mjs';

export const VIEWPORT = { width: 1280, height: 800 };

// Mirrors the reported picker: 36 tiles (enough to overflow max-height), mostly send-mode (normal), some
// shell. Index 0 is the tile we click.
export const SHORTCUTS = [
  '🎱', '👍', '🚙', '🏎️', '🚀', '💭', '🗒️', '🥪', '🛳️', '🤏',
  '0️⃣', 'y', '🧟', '🛠️', '💾', '💾>', '🔁', '🤔?', '📖', '🪵',
  '🌳', '🪚', '>_', '📂', '⬇️', '🌍', '🆚', '🧩', '4', '🚧',
  '🧪', '📦', '🔍', '🧹', '📝', '✅',
].map((key, i) => ({
  key,
  value: `shortcut value ${i}`,
  mode: [18, 19, 20, 22, 23, 24, 25, 26, 29].includes(i) ? 'shell' : 'normal',
}));

export const CLICK_INDEX = 0;

// Installed in the page before the click. Records the popup geometry and the
// event target for each step of the click.
function installRecorder() {
  const popup = document.querySelector('.shortcut-picker-popup');
  const log = [];
  window.__pickerLog = log;
  const t0 = performance.now();
  const describe = (el) => {
    if (!el || !el.tagName) return String(el);
    if (el === popup) return 'popup';
    const tile = el.closest && el.closest('.shortcut-picker-item');
    if (tile) return 'tile:' + [...popup.querySelectorAll('.shortcut-picker-item')].indexOf(tile);
    const ref = el.getAttribute && el.getAttribute('x-ref');
    return el.tagName.toLowerCase() + (ref ? '[' + ref + ']' : '') + (el.className && typeof el.className === 'string' ? '.' + el.className.split(' ')[0] : '');
  };
  const rect = () => {
    const r = popup.getBoundingClientRect();
    return { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) };
  };
  const rec = (type, target) => log.push({
    type,
    t: Math.round(performance.now() - t0),
    target: describe(target),
    rect: rect(),
    scrollTop: popup.scrollTop,
    scrollHeight: popup.scrollHeight,
    clientHeight: popup.clientHeight,
    popupVisible: getComputedStyle(popup).display !== 'none',
    active: describe(document.activeElement),
  });
  window.__pickerRec = rec;
  for (const type of ['pointerdown', 'mousedown', 'pointerup', 'mouseup', 'click', 'focusin', 'focusout']) {
    document.addEventListener(type, (e) => rec(type, e.target), true);
  }
  let mutations = 0;
  new MutationObserver((list) => { mutations += list.length; }).observe(popup, { childList: true, subtree: true, attributes: true });
  window.__pickerMutations = () => mutations;
}

// macOS with "Show scroll bars: Always" (or a mouse attached) draws a classic
// scrollbar that takes layout width, as in the reported screenshot. Headless
// browsers use overlay scrollbars, so emulate the classic one with CSS.
const CLASSIC_SCROLLBAR_CSS = '::-webkit-scrollbar{width:15px;height:15px}::-webkit-scrollbar-thumb{background:#888;border-radius:8px}';

// clickAt: 'center' clicks the middle of the tile; 'edge' clicks 1px inside its
// right edge, where a :active shrink transform pulls the tile out from under
// the pointer before mouseup. pressMs is how long the button is held.
// shortcuts overrides the injected set (default SHORTCUTS). ref builds the
// server from that git ref instead of the working tree (e.g. the pre-fix CSS).
export async function capture({ engine = 'chromium', classicScrollbars = true, clickAt = 'center', pressMs = 80, shortcuts = SHORTCUTS, ref } = {}) {
  const lib = await loadPlaywright();
  if (!lib) throw new Error('playwright not found (set PLAYWRIGHT_MODULE)');
  const server = await startServer({ ref });
  let browser = null;
  try {
    // Playwright's headless Chromium passes --hide-scrollbars, which suppresses
    // the classic scrollbar this repro depends on.
    browser = engine === 'chromium' ? await lib.chromium.launch({ ...getLaunchOptions(), ignoreDefaultArgs: ['--hide-scrollbars'] }) : await lib[engine].launch(process.env.PLAYWRIGHT_WEBKIT ? { executablePath: process.env.PLAYWRIGHT_WEBKIT } : {});
    const ctx = await browser.newContext({ viewport: VIEWPORT });
    await ctx.addInitScript((key) => { try { localStorage.setItem('apiKey', key); } catch { /* ignore */ } }, server.key);
    await ctx.route('**/api/settings/exists', (r) => r.fulfill({ json: { exists: true } }));
    await ctx.route('**/api/settings', async (r) => {
      if (r.request().method() !== 'GET') return r.continue();
      const res = await r.fetch();
      const body = await res.json().catch(() => ({}));
      return r.fulfill({ response: res, json: { ...body, shortcuts } });
    });
    if (classicScrollbars) {
      await ctx.addInitScript((css) => {
        document.addEventListener('DOMContentLoaded', () => {
          const st = document.createElement('style');
          st.textContent = css;
          document.head.appendChild(st);
        });
      }, CLASSIC_SCROLLBAR_CSS);
    }
    const page = await ctx.newPage();
    const pageErrors = [];
    page.on('pageerror', (e) => pageErrors.push(String(e)));
    const sent = [];
    page.on('request', (req) => {
      if (req.method() === 'POST' && /\/api\/sessions\/[^/]+\/instruct$/.test(req.url())) {
        try { sent.push(JSON.parse(req.postData() || '{}').message); } catch { sent.push(null); }
      }
    });
    await page.goto(server.base + '/', { waitUntil: 'domcontentloaded' });
    const ta = page.locator('textarea[x-ref="promptInput"]');
    await ta.waitFor({ state: 'visible', timeout: 15000 });
    await page.waitForFunction(() => document.querySelectorAll('.shortcut-picker-item').length > 0, null, { timeout: 15000 });
    await page.waitForTimeout(500);

    // 1. Focus the prompt textarea.
    await ta.click();
    // 2. Open the picker.
    await page.locator('.shortcut-picker-btn').click();
    const popup = page.locator('.shortcut-picker-popup');
    await popup.waitFor({ state: 'visible', timeout: 5000 });
    await page.waitForTimeout(200);
    const openState = await page.evaluate(() => {
      const p = document.querySelector('.shortcut-picker-popup');
      const r = p.getBoundingClientRect();
      return {
        rect: { x: Math.round(r.x), y: Math.round(r.y), w: Math.round(r.width), h: Math.round(r.height) },
        scrollHeight: p.scrollHeight,
        clientHeight: p.clientHeight,
        scrolls: p.scrollHeight > p.clientHeight,
        tiles: p.querySelectorAll('.shortcut-picker-item').length,
        columns: getComputedStyle(p).gridTemplateColumns.split(' ').length,
        active: document.activeElement && (document.activeElement.getAttribute('x-ref') || document.activeElement.tagName.toLowerCase()),
      };
    });
    await page.evaluate(installRecorder);

    // 3. Click one send-mode tile once: a real mouse down, a human-length
    // press, and a mouse up at the same screen point.
    const tile = page.locator('.shortcut-picker-item').nth(CLICK_INDEX);
    const box = await tile.boundingBox();
    const cx = clickAt === 'edge' ? box.x + box.width - 1 : box.x + box.width / 2;
    const cy = box.y + box.height / 2;
    await page.mouse.move(cx, cy);
    await page.mouse.down();
    await page.waitForTimeout(pressMs);
    await page.evaluate(() => window.__pickerRec('before-mouseup', document.activeElement));
    const pressedTransform = await tile.evaluate((el) => getComputedStyle(el).transform);
    const underPointer = await page.evaluate(({ x, y }) => {
      const el = document.elementFromPoint(x, y);
      const t = el && el.closest('.shortcut-picker-item');
      return t ? 'tile:' + [...document.querySelectorAll('.shortcut-picker-item')].indexOf(t) : (el && el.className) || String(el);
    }, { x: cx, y: cy });
    await page.mouse.up();
    await page.waitForTimeout(600);

    const log = await page.evaluate(() => window.__pickerLog.slice());
    const mutations = await page.evaluate(() => window.__pickerMutations());
    const pickerOpenAfter = await popup.isVisible();
    const promptAfter = await ta.inputValue();
    await ctx.close();
    return {
      engine,
      classicScrollbars,
      viewport: VIEWPORT,
      clickAt,
      pressMs,
      clickedTile: { index: CLICK_INDEX, ...shortcuts[CLICK_INDEX], point: { x: Math.round(cx), y: Math.round(cy) } },
      pressedTransform,
      underPointerBeforeMouseup: underPointer,
      openState,
      log,
      popupMutationsDuringClick: mutations,
      sent,
      promptAfter,
      pickerOpenAfter,
      pageErrors,
    };
  } finally {
    if (browser) await browser.close();
    server.stop();
  }
}

// Reduce a capture to the facts the bug is judged on.
export function summarize(c) {
  const first = (type) => c.log.find((e) => e.type === type) || null;
  const down = first('mousedown');
  const up = first('mouseup');
  const click = first('click');
  const moved = !!(down && up) && (down.rect.x !== up.rect.x || down.rect.y !== up.rect.y || down.rect.w !== up.rect.w || down.rect.h !== up.rect.h || down.scrollTop !== up.scrollTop);
  return {
    sentOnFirstClick: c.sent.includes(c.clickedTile.value),
    pickerClosed: !c.pickerOpenAfter,
    popupScrolls: c.openState.scrolls,
    popupMovedBetweenDownAndUp: moved,
    rectAtMousedown: down && down.rect,
    rectAtMouseup: up && up.rect,
    mousedownTarget: down && down.target,
    mouseupTarget: up && up.target,
    clickTarget: click && click.target,
    focusChanges: c.log.filter((e) => e.type === 'focusin' || e.type === 'focusout').map((e) => `${e.type}:${e.target}`),
  };
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const engine = process.argv.includes('--webkit') ? 'webkit' : 'chromium';
  const c = await capture({ engine, classicScrollbars: !process.argv.includes('--overlay-scrollbars') });
  console.log(JSON.stringify({ summary: summarize(c), capture: c }, null, 2));
}
