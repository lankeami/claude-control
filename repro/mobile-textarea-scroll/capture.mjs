// Issue #391: Playwright capture of the chat textarea scroll behaviour on
// phone, tablet and desktop viewports.
//
//   node repro/mobile-textarea-scroll/capture.mjs        # writes captures/*.json
//
// Builds the Go server into a temp dir, starts it on a free port with an
// isolated HOME/DB, registers one hook session with a long fake transcript,
// then for each profile: loads the web UI, focuses the chat textarea, types,
// and records the event sequence via instrument.js.
import { spawn, execFileSync } from 'node:child_process';
import { mkdtempSync, writeFileSync, readFileSync, mkdirSync, existsSync, readdirSync, rmSync } from 'node:fs';
import { tmpdir, homedir } from 'node:os';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { createServer } from 'node:net';

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = join(here, '..', '..');
const instrumentSrc = readFileSync(join(here, 'instrument.js'), 'utf8');

const IPHONE_UA = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1';
const IPAD_UA = 'Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1';

const phone = { viewport: { width: 390, height: 844 }, userAgent: IPHONE_UA, hasTouch: true, isMobile: true, deviceScaleFactor: 3 };
const tabletPortrait = { viewport: { width: 1024, height: 1366 }, userAgent: IPAD_UA, hasTouch: true, isMobile: true, deviceScaleFactor: 2 };
const tabletLandscape = { viewport: { width: 1366, height: 1024 }, userAgent: IPAD_UA, hasTouch: true, isMobile: true, deviceScaleFactor: 2 };

// Keyboard heights approximate iOS 18 (phone with QuickType bar, iPad).
export const PROFILES = [
  { profile: 'desktop', context: { viewport: { width: 1440, height: 900 } }, kb: null },
  { profile: 'phone', context: phone, kb: null },
  { profile: 'phone-keyboard', context: phone, kb: { height: 336 } },
  { profile: 'tablet-portrait', context: tabletPortrait, kb: null },
  { profile: 'tablet-portrait-keyboard', context: tabletPortrait, kb: { height: 400 } },
  { profile: 'tablet-landscape', context: tabletLandscape, kb: null },
  { profile: 'tablet-landscape-keyboard', context: tabletLandscape, kb: { height: 420 } },
];

const TYPED = 'testing the textarea';

// The app as it was after #389 and before the #391 fix. Pinned to a commit
// (not `main`, which contains the fix once #392 merges) so the "pre-fix
// reproduces the loop" check stays meaningful.
export const PRE_FIX_REF = '68a4f9a';

// `ref` is passed to `git archive`; refuse anything git would parse as an
// option.
export function assertSafeRef(ref) {
  if (typeof ref !== 'string' || ref === '' || ref.startsWith('-')) {
    throw new Error(`invalid git ref: ${JSON.stringify(ref)}`);
  }
  return ref;
}

const refDir = (ref) => join(here, 'captures', 'ref-' + ref.replace(/[^\w.-]/g, '_'));

// Where screenshots go when the caller does not pick a directory: only a
// capture that writes fixtures updates the committed evidence; working-tree
// builds go to docs/evidence/issue-391, ref builds next to their captures.
export function defaultScreenshotDir({ write, ref }) {
  if (!write) return null;
  return ref ? join(refDir(ref), 'screenshots') : join(repoRoot, 'docs', 'evidence', 'issue-391');
}

let pw = null;
let launchOptions = {};
export const getLaunchOptions = () => launchOptions;

// The Playwright package version and the browsers in ms-playwright/ often
// drift apart; try the bundled browser, then any installed headless shell,
// then the system Chrome channel.
async function workingLaunchOptions(lib) {
  const tries = [{}];
  if (process.env.PLAYWRIGHT_CHROMIUM) tries.unshift({ executablePath: process.env.PLAYWRIGHT_CHROMIUM });
  const cache = join(homedir(), 'Library', 'Caches', 'ms-playwright');
  if (existsSync(cache)) {
    for (const d of readdirSync(cache).filter((n) => n.startsWith('chromium_headless_shell-')).sort().reverse()) {
      for (const sub of readdirSync(join(cache, d))) {
        const exe = join(cache, d, sub, 'chrome-headless-shell');
        if (existsSync(exe)) tries.push({ executablePath: exe });
      }
    }
  }
  tries.push({ channel: 'chrome' });
  for (const opts of tries) {
    try { const b = await lib.chromium.launch(opts); await b.close(); return opts; } catch { /* next */ }
  }
  return null;
}
export async function loadPlaywright() {
  if (pw) return pw;
  const candidates = [];
  if (process.env.PLAYWRIGHT_MODULE) candidates.push(process.env.PLAYWRIGHT_MODULE);
  candidates.push('playwright');
  const npx = join(homedir(), '.npm', '_npx');
  if (existsSync(npx)) {
    for (const d of readdirSync(npx)) {
      const p = join(npx, d, 'node_modules', 'playwright', 'index.mjs');
      if (existsSync(p)) candidates.push(pathToFileURL(p).href);
    }
  }
  for (const c of candidates) {
    try {
      const mod = await import(c);
      const lib = mod.chromium ? mod : mod.default;
      if (lib && lib.chromium) {
        const opts = await workingLaunchOptions(lib);
        if (opts) { pw = lib; launchOptions = opts; return pw; }
      }
    } catch { /* try next */ }
  }
  return null;
}

function freePort() {
  return new Promise((resolve, reject) => {
    const s = createServer();
    s.listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => resolve(port)); });
    s.on('error', reject);
  });
}

function fakeTranscript(path) {
  const lines = [];
  for (let i = 0; i < 30; i++) {
    lines.push(JSON.stringify({ type: 'user', message: { role: 'user', content: `Question ${i}: how does the layout behave when the keyboard opens?` } }));
    lines.push(JSON.stringify({ type: 'assistant', message: { role: 'assistant', content: [{ type: 'text', text: `Answer ${i}. `.repeat(12) }] } }));
  }
  writeFileSync(path, lines.join('\n') + '\n');
}

// With `ref`, the server (and its embedded web UI) is built from that git
// ref instead of the working tree, e.g. ref 'main' to capture the pre-fix app.
function buildServer(work, ref) {
  const bin = join(work, 'cc-server');
  let srcDir = join(repoRoot, 'server');
  if (ref) {
    const src = join(work, 'src');
    mkdirSync(src);
    const tar = execFileSync('git', ['-C', repoRoot, 'archive', assertSafeRef(ref), 'server'], { maxBuffer: 1 << 30 });
    execFileSync('tar', ['-x', '-C', src], { input: tar });
    srcDir = join(src, 'server');
  }
  execFileSync('go', ['build', '-o', bin, '.'], { cwd: srcDir, stdio: 'inherit' });
  return bin;
}

export async function startServer({ ref } = {}) {
  const work = mkdtempSync(join(tmpdir(), 'cc-391-'));
  const bin = (!ref && process.env.CC_SERVER_BIN) || buildServer(work, ref);
  const home = join(work, 'home');
  const dbDir = join(work, 'db');
  mkdirSync(home); mkdirSync(dbDir);
  const key = 'sk-repro391' + Math.random().toString(16).slice(2);
  writeFileSync(join(dbDir, 'api.key'), key);
  const port = await freePort();
  const env = { ...process.env, HOME: home, NGROK_AUTHTOKEN: '', PORT: '' };
  const proc = spawn(bin, ['--port', String(port), '--db', join(dbDir, 'claude.db')],
    { env, stdio: ['ignore', 'pipe', 'pipe'] });
  let out = '';
  proc.stdout.on('data', (d) => { out += d; });
  proc.stderr.on('data', (d) => { out += d; });
  const base = `http://127.0.0.1:${port}`;
  const auth = { Authorization: `Bearer ${key}` };
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base + '/api/status', { headers: auth })).ok) break; } catch { /* not up yet */ }
    if (i === 99) { proc.kill(); throw new Error('server did not start:\n' + out); }
    await new Promise((r) => setTimeout(r, 100));
  }
  const transcript = join(work, 'transcript.jsonl');
  fakeTranscript(transcript);
  const reg = await fetch(base + '/api/sessions/register', {
    method: 'POST', headers: { ...auth, 'Content-Type': 'application/json' },
    body: JSON.stringify({ computer_name: 'repro', project_path: '/tmp/repro-391', transcript_path: transcript }),
  });
  if (!reg.ok) { proc.kill(); throw new Error('register failed: ' + reg.status); }
  return {
    base, key,
    stop: () => { proc.kill(); try { rmSync(work, { recursive: true, force: true }); } catch { /* ignore */ } },
  };
}

async function captureProfile(browser, server, p, screenshotDir = null) {
  const ctx = await browser.newContext(p.context);
  await ctx.addInitScript(([key, kb]) => {
    try { localStorage.setItem('apiKey', key); } catch { /* ignore */ }
    if (kb) window.__kbModel = kb;
  }, [server.key, p.kb]);
  await ctx.addInitScript(instrumentSrc);
  // Skip the first-run settings modal; it would cover the chat input.
  await ctx.route('**/api/settings/exists', (r) => r.fulfill({ json: { exists: true } }));
  const page = await ctx.newPage();
  const consoleErrors = [];
  page.on('pageerror', (e) => consoleErrors.push(String(e)));
  await page.goto(server.base + '/', { waitUntil: 'domcontentloaded' });
  const ta = page.locator('textarea[x-ref="promptInput"]');
  await ta.waitFor({ state: 'visible', timeout: 15000 });
  // Let the transcript render and initial scrolls settle. Note: selecting a
  // session auto-focuses the textarea, so on keyboard profiles the emulated
  // keyboard is already open by the time layout is measured.
  await page.waitForTimeout(800);
  const layout = await page.evaluate(() => {
    const se = document.scrollingElement;
    const r = document.querySelector('textarea[x-ref="promptInput"]').getBoundingClientRect();
    return {
      innerHeight: window.innerHeight,
      scrollHeight: se.scrollHeight, clientHeight: se.clientHeight,
      documentScrollable: se.scrollHeight > se.clientHeight,
      htmlOverflow: getComputedStyle(document.documentElement).overflow,
      textareaBottom: Math.round(r.bottom),
    };
  });
  await page.evaluate(() => { window.__scrollRec('mark:before-focus'); window.__startSampling(10); });
  if (p.context.hasTouch) await ta.tap(); else await ta.click();
  await page.waitForTimeout(300);
  await page.evaluate(() => window.__scrollRec('mark:typing-start'));
  await ta.pressSequentially(TYPED, { delay: 40 });
  await page.waitForTimeout(300);
  await page.evaluate(() => { window.__stopSampling(); window.__scrollRec('mark:typing-end'); });
  const log = await page.evaluate(() => window.__scrollLog.slice());
  const focusedAtEnd = await page.evaluate(() => document.activeElement && document.activeElement.getAttribute('x-ref'));
  // Screenshot with the textarea still focused and the typed text in it.
  // Headless Chromium draws no keyboard; the emulated one is only geometry.
  let screenshot = null;
  if (screenshotDir) {
    mkdirSync(screenshotDir, { recursive: true });
    screenshot = join(screenshotDir, `${p.profile}.png`);
    await page.screenshot({ path: screenshot });
  }
  await ctx.close();
  return { profile: p.profile, viewport: p.context.viewport, keyboardModel: p.kb, layoutBeforeTap: layout, focusedAtEnd, consoleErrors, screenshot, log };
}

// Reduce a capture to the numbers the loop is judged on.
export function summarize(result) {
  const log = result.log;
  const start = log.findIndex((e) => e.type === 'mark:typing-start');
  const end = log.findIndex((e) => e.type === 'mark:typing-end');
  const typing = log.slice(start, end);
  const fromApp = (e) => e.type === 'call:scrollTo' && /app\.js/.test(e.caller || '');
  const appScrollToDuringTyping = typing.filter(fromApp).length;
  let panFlipsDuringTyping = 0;
  let prev = null;
  for (const e of typing) {
    if (e.type !== 'kb-pan') continue;
    const panned = e.offsetTop > 0;
    if (prev !== null && panned !== prev) panFlipsDuringTyping++;
    prev = panned;
  }
  // Sample-based view: does the visible position (document scroll plus the
  // visual viewport pan) flip between "at rest" and "moved", and does the
  // textarea lose focus at any sampled moment?
  const samples = typing.filter((e) => e.type === 'sample');
  let sampleOscillations = 0;
  let prevMoved = null;
  for (const e of samples) {
    const moved = (e.scrollTop || 0) + (e.vvOffsetTop || 0) > 0;
    if (prevMoved !== null && moved !== prevMoved) sampleOscillations++;
    prevMoved = moved;
  }
  // Direction changes of the visible position: sign flips between
  // consecutive non-zero deltas. A single settle (e.g. the caret-reveal pan
  // finishing) is fine; a second change means the page is bouncing.
  let directionChanges = 0;
  let prevPos = null;
  let prevDir = 0;
  for (const e of samples) {
    const pos = (e.scrollTop || 0) + (e.vvOffsetTop || 0);
    if (prevPos !== null && pos !== prevPos) {
      const dir = Math.sign(pos - prevPos);
      if (prevDir !== 0 && dir !== prevDir) directionChanges++;
      prevDir = dir;
    }
    prevPos = pos;
  }
  // The textarea must overlap the visible part of the viewport (the visual
  // viewport, i.e. above the keyboard) in every sample. 2px tolerance for
  // sub-pixel rounding.
  const textareaHiddenSamples = samples.filter((e) => {
    if (e.taTop == null || e.taBottom == null || e.vvHeight == null) return false;
    const top = e.vvOffsetTop || 0;
    const bottom = top + e.vvHeight;
    return e.taBottom > bottom + 2 || e.taTop < top - 2 || e.taBottom <= e.taTop;
  }).length;
  return {
    profile: result.profile,
    directionChanges,
    textareaHiddenSamples,
    focusedTextarea: log.some((e) => e.type === 'focus'),
    focusedAtEnd: result.focusedAtEnd === 'promptInput',
    appScrollToTotal: log.filter(fromApp).length,
    appScrollToDuringTyping,
    vvEventsDuringTyping: typing.filter((e) => e.type.startsWith('vv:')).length,
    panFlipsDuringTyping,
    samplesDuringTyping: samples.length,
    sampleOscillations,
    focusLostSamples: samples.filter((e) => e.activeElement !== 'promptInput').length,
    loopDetected: appScrollToDuringTyping >= 3 && panFlipsDuringTyping >= 3,
  };
}

export async function runAll({ write = false, ref = null, profiles = null, screenshotDir = null } = {}) {
  const lib = await loadPlaywright();
  if (!lib) throw new Error('playwright not found (set PLAYWRIGHT_MODULE)');
  const selected = profiles ? PROFILES.filter((p) => profiles.includes(p.profile)) : PROFILES;
  if (selected.length === 0) throw new Error('no matching profiles: ' + profiles);
  const shotDir = screenshotDir || defaultScreenshotDir({ write, ref });
  const results = [];
  const server = await startServer({ ref });
  let browser = null;
  try {
    // Launch inside the try so a failed launch still stops the server.
    browser = await lib.chromium.launch(launchOptions);
    for (const p of selected) results.push(await captureProfile(browser, server, p, shotDir));
  } finally {
    if (browser) await browser.close();
    server.stop();
  }
  if (write) {
    const dir = ref ? refDir(ref) : join(here, 'captures');
    mkdirSync(dir, { recursive: true });
    for (const r of results) {
      const shot = r.screenshot ? relative(repoRoot, r.screenshot) : null;
      writeFileSync(join(dir, `${r.profile}.json`), JSON.stringify({ ...r, screenshot: shot, summary: summarize(r) }, null, 2) + '\n');
    }
    writeFileSync(join(dir, 'summary.json'), JSON.stringify(results.map(summarize), null, 2) + '\n');
  }
  return results;
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  // node capture.mjs [--ref <git-ref>] [--profile <name>]...
  const args = process.argv.slice(2);
  const opt = (name) => args.flatMap((a, i) => (a === name ? [args[i + 1]] : []));
  const ref = opt('--ref')[0] || null;
  const profiles = opt('--profile');
  const results = await runAll({ write: true, ref, profiles: profiles.length ? profiles : null });
  console.table(results.map(summarize));
}
