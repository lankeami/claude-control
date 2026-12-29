// Issue #404 review: the near-square shortcut grid must still fit its
// container. Opens the picker for several set sizes and container widths and
// records the grid geometry: column count, tile rects (for overlap checks),
// horizontal overflow and the empty-state layout.
//
//   node repro/shortcut-picker-double-click/grid-fit.mjs
import { pathToFileURL } from 'node:url';
import { loadPlaywright, startServer, getLaunchOptions } from '../mobile-textarea-scroll/capture.mjs';

const IPHONE_UA = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1';
const DESKTOP = { viewport: { width: 1280, height: 800 } };
const PHONE = { viewport: { width: 375, height: 812 }, userAgent: IPHONE_UA, hasTouch: true, isMobile: true, deviceScaleFactor: 3 };

export const makeSet = (n) => Array.from({ length: n }, (_, i) => ({ key: `k${i}`, value: `shortcut value ${i}`, mode: 'normal' }));

// barWidth narrows the .instruction-bar query container, standing in for the
// chat column with the Files panel open.
export const SCENARIOS = [
  { name: 'desktop-9', mobile: false, context: DESKTOP, count: 9 },
  { name: 'desktop-60', mobile: false, context: DESKTOP, count: 60 },
  { name: 'desktop-200', mobile: false, context: DESKTOP, count: 200 },
  { name: 'desktop-32-narrow', mobile: false, context: DESKTOP, count: 32, barWidth: 300 },
  { name: 'desktop-empty', mobile: false, context: DESKTOP, count: 0 },
  { name: 'phone-9', mobile: true, context: PHONE, count: 9 },
  { name: 'phone-36', mobile: true, context: PHONE, count: 36 },
  { name: 'phone-60', mobile: true, context: PHONE, count: 60 },
  { name: 'phone-empty', mobile: true, context: PHONE, count: 0 },
];

async function measure(page) {
  return page.evaluate(() => {
    const p = document.querySelector('.shortcut-picker-popup');
    const cs = getComputedStyle(p);
    const r = p.getBoundingClientRect();
    const items = [...p.querySelectorAll('.shortcut-picker-item')].map((el) => {
      const t = el.getBoundingClientRect();
      return { left: t.left, right: t.right, top: t.top, bottom: t.bottom, w: t.width, h: t.height };
    });
    const empty = p.querySelector('.shortcut-picker-empty');
    const er = empty && empty.getBoundingClientRect();
    const lineHeight = empty && parseFloat(getComputedStyle(empty).lineHeight);
    return {
      display: cs.display,
      columns: cs.gridTemplateColumns.split(' ').filter(Boolean).length,
      rect: { left: r.left, right: r.right, w: r.width },
      scrollWidth: p.scrollWidth,
      clientWidth: p.clientWidth,
      items,
      empty: empty ? { h: er.height, lineHeight, w: er.width } : null,
    };
  });
}

async function runScenario(browser, server, sc) {
  const ctx = await browser.newContext({ ...sc.context, colorScheme: 'light' });
  await ctx.addInitScript((key) => { try { localStorage.setItem('apiKey', key); } catch { /* ignore */ } }, server.key);
  await ctx.route('**/api/settings/exists', (r) => r.fulfill({ json: { exists: true } }));
  await ctx.route('**/api/settings', async (r) => {
    if (r.request().method() !== 'GET') return r.continue();
    const res = await r.fetch();
    const body = await res.json().catch(() => ({}));
    return r.fulfill({ response: res, json: { ...body, shortcuts: makeSet(sc.count) } });
  });
  const page = await ctx.newPage();
  const pageErrors = [];
  page.on('pageerror', (e) => pageErrors.push(String(e)));
  try {
    await page.goto(server.base + '/', { waitUntil: 'domcontentloaded' });
    await page.locator('textarea[x-ref="promptInput"]').waitFor({ state: 'visible', timeout: 15000 });
    if (sc.count > 0) {
      await page.waitForFunction((n) => document.querySelectorAll('.shortcut-picker-item').length === n, sc.count, { timeout: 15000 });
    }
    await page.waitForTimeout(500);
    if (sc.barWidth) {
      await page.evaluate((w) => {
        const bar = document.querySelector('.instruction-bar');
        bar.style.width = `${w}px`;
        bar.style.maxWidth = `${w}px`;
      }, sc.barWidth);
    }
    const closedDisplay = await page.evaluate(() => getComputedStyle(document.querySelector('.shortcut-picker-popup')).display);
    await (sc.mobile ? page.locator('.shortcut-picker-btn').tap() : page.locator('.shortcut-picker-btn').click());
    await page.locator('.shortcut-picker-popup').waitFor({ state: 'visible', timeout: 5000 });
    await page.waitForTimeout(200);
    const open = await measure(page);
    const barContentWidth = await page.evaluate(() => {
      const bar = document.querySelector('.instruction-bar');
      const s = getComputedStyle(bar);
      return bar.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight);
    });
    return { ...sc, context: undefined, closedDisplay, open, barContentWidth, pageErrors };
  } finally {
    await ctx.close();
  }
}

export async function gridFit({ ref } = {}) {
  const lib = await loadPlaywright();
  if (!lib) throw new Error('playwright not found (set PLAYWRIGHT_MODULE)');
  const server = await startServer({ ref });
  const browser = await lib.chromium.launch(getLaunchOptions());
  try {
    const out = [];
    for (const sc of SCENARIOS) out.push(await runScenario(browser, server, sc));
    return out;
  } finally {
    await browser.close();
    server.stop();
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  console.log(JSON.stringify(await gridFit(), (k, v) => (k === 'items' ? `${v.length} items` : v), 2));
}
