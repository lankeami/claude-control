// Issue #399: visual + behavioural verification of the enlarged shortcut
// picker across desktop (1280x800, 1024x768) and phone (390x844) viewports in
// light and dark colour schemes.
//
//   node repro/shortcut-picker-double-click/verify.mjs [--shots <dir>]
//
// For each matrix cell it opens the picker, records its geometry (scrolling,
// viewport fit, backdrop), saves a screenshot, clicks/taps an insert-mode tile
// (the prompt is filled and the picker stays open), then clicks/taps a
// send-mode tile once (the prompt is sent and the picker closes).
import { mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { pathToFileURL } from 'node:url';
import { loadPlaywright, startServer, getLaunchOptions } from '../mobile-textarea-scroll/capture.mjs';
import { SHORTCUTS } from './capture.mjs';

const IPHONE_UA = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1';

export const VIEWPORTS = [
  { name: 'desktop-1280x800', mobile: false, context: { viewport: { width: 1280, height: 800 } } },
  { name: 'desktop-1024x768', mobile: false, context: { viewport: { width: 1024, height: 768 } } },
  { name: 'phone-390x844', mobile: true, context: { viewport: { width: 390, height: 844 }, userAgent: IPHONE_UA, hasTouch: true, isMobile: true, deviceScaleFactor: 3 } },
];
export const SCHEMES = ['light', 'dark'];

// 32 tiles (the count that overflowed the pre-fix picker); the last two are
// insert-mode so the matrix exercises all three tile modes.
export const INSERT_INDEX = 30;
export const SEND_INDEX = 0;
export const SET = SHORTCUTS.slice(0, 32).map((s, i) => (i >= INSERT_INDEX ? { ...s, value: `inserted text ${i}`, mode: 'insert' } : s));

const luminance = (rgb) => {
  const m = rgb.match(/\d+(\.\d+)?/g);
  if (!m) return null;
  const [r, g, b] = m.slice(0, 3).map(Number);
  return (0.299 * r + 0.587 * g + 0.114 * b) / 255;
};

async function measure(page) {
  return page.evaluate(() => {
    const p = document.querySelector('.shortcut-picker-popup');
    const b = document.querySelector('.shortcut-picker-backdrop');
    const r = p.getBoundingClientRect();
    const br = b.getBoundingClientRect();
    const bs = getComputedStyle(b);
    // A tile clipped by an overflow:hidden ancestor (or covered by another
    // panel) is not hit at its centre even though it is inside the viewport.
    const items = [...p.querySelectorAll('.shortcut-picker-item')];
    const unreachable = items.map((el, i) => {
      const tr = el.getBoundingClientRect();
      const hit = document.elementFromPoint(tr.left + tr.width / 2, tr.top + tr.height / 2);
      return hit && hit.closest('.shortcut-picker-item') === el ? -1 : i;
    }).filter((i) => i >= 0);
    return {
      unreachable,
      visible: getComputedStyle(p).display !== 'none',
      rect: { top: Math.round(r.top), left: Math.round(r.left), right: Math.round(r.right), bottom: Math.round(r.bottom), w: Math.round(r.width), h: Math.round(r.height) },
      scrollHeight: p.scrollHeight,
      clientHeight: p.clientHeight,
      tiles: p.querySelectorAll('.shortcut-picker-item').length,
      columns: getComputedStyle(p).gridTemplateColumns.split(' ').length,
      background: getComputedStyle(p).backgroundColor,
      backdrop: {
        display: bs.display,
        rect: { w: Math.round(br.width), h: Math.round(br.height) },
        zIndex: Number(bs.zIndex) || 0,
      },
      popupZ: Number(getComputedStyle(p).zIndex) || 0,
      viewport: { w: window.innerWidth, h: window.innerHeight },
    };
  });
}

async function runCell(browser, server, vp, scheme, shotDir) {
  const ctx = await browser.newContext({ ...vp.context, colorScheme: scheme });
  await ctx.addInitScript((key) => { try { localStorage.setItem('apiKey', key); } catch { /* ignore */ } }, server.key);
  await ctx.route('**/api/settings/exists', (r) => r.fulfill({ json: { exists: true } }));
  await ctx.route('**/api/settings', async (r) => {
    if (r.request().method() !== 'GET') return r.continue();
    const res = await r.fetch();
    const body = await res.json().catch(() => ({}));
    return r.fulfill({ response: res, json: { ...body, shortcuts: SET } });
  });
  const page = await ctx.newPage();
  const pageErrors = [];
  page.on('pageerror', (e) => pageErrors.push(String(e)));
  const sent = [];
  page.on('request', (req) => {
    if (req.method() === 'POST' && /\/api\/sessions\/[^/]+\/instruct$/.test(req.url())) {
      try { sent.push(JSON.parse(req.postData() || '{}').message); } catch { sent.push(null); }
    }
  });
  const press = (loc) => (vp.mobile ? loc.tap() : loc.click());
  try {
    await page.goto(server.base + '/', { waitUntil: 'domcontentloaded' });
    const ta = page.locator('textarea[x-ref="promptInput"]');
    await ta.waitFor({ state: 'visible', timeout: 15000 });
    await page.waitForFunction(() => document.querySelectorAll('.shortcut-picker-item').length > 0, null, { timeout: 15000 });
    await page.waitForTimeout(500);
    const popup = page.locator('.shortcut-picker-popup');
    const popupDisplay = () => page.evaluate(() => getComputedStyle(document.querySelector('.shortcut-picker-popup')).display);
    const closedBefore = await popupDisplay();

    await press(page.locator('.shortcut-picker-btn'));
    await popup.waitFor({ state: 'visible', timeout: 5000 });
    await page.waitForTimeout(200);
    const open = await measure(page);
    open.backgroundLuminance = luminance(open.background);
    const screenshot = join(shotDir, `${vp.name}-${scheme}.png`);
    await page.screenshot({ path: screenshot });

    // Insert-mode tile: fills the prompt, sends nothing, picker stays open.
    await press(page.locator('.shortcut-picker-item').nth(INSERT_INDEX));
    await page.waitForTimeout(300);
    const afterInsert = {
      prompt: await ta.inputValue(),
      pickerOpen: await popup.isVisible(),
      sent: sent.slice(),
    };

    // Send-mode tile: one click/tap sends and closes the picker.
    await press(page.locator('.shortcut-picker-item').nth(SEND_INDEX));
    await page.waitForTimeout(600);
    const afterSend = { pickerOpen: await popup.isVisible(), display: await popupDisplay(), sent: sent.slice() };

    // Mobile: tapping the backdrop dismisses the sheet.
    let backdropDismiss = null;
    if (vp.mobile) {
      await press(page.locator('.shortcut-picker-btn'));
      await popup.waitFor({ state: 'visible', timeout: 5000 });
      await page.locator('.shortcut-picker-backdrop').tap({ position: { x: 20, y: 20 } });
      await page.waitForTimeout(300);
      backdropDismiss = { pickerOpen: await popup.isVisible() };
    }

    return { name: vp.name, scheme, mobile: vp.mobile, closedBefore, open, afterInsert, afterSend, backdropDismiss, screenshot, pageErrors };
  } finally {
    await ctx.close();
  }
}

export async function verify({ shotDir = join(tmpdir(), 'cc-399-shots'), ref } = {}) {
  const lib = await loadPlaywright();
  if (!lib) throw new Error('playwright not found (set PLAYWRIGHT_MODULE)');
  mkdirSync(shotDir, { recursive: true });
  const server = await startServer({ ref });
  const browser = await lib.chromium.launch(getLaunchOptions());
  try {
    const cells = [];
    for (const vp of VIEWPORTS) {
      for (const scheme of SCHEMES) cells.push(await runCell(browser, server, vp, scheme, shotDir));
    }
    return cells;
  } finally {
    await browser.close();
    server.stop();
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  const i = process.argv.indexOf('--shots');
  const cells = await verify(i > 0 ? { shotDir: process.argv[i + 1] } : {});
  console.log(JSON.stringify(cells, null, 2));
}
