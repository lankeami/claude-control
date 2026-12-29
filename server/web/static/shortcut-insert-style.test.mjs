import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const css = readFileSync(join(dir, 'style.css'), 'utf8');

// Issue #406: insert-mode shortcut tiles get a light blue fill matching the
// recently-active session row (.session-item.recently-active), not just a
// blue border.

// Return the body of each `@media (prefers-color-scheme: dark)` block,
// matching braces so nested rules are included.
function darkBlocks(src) {
  const blocks = [];
  const re = /@media\s*\(prefers-color-scheme:\s*dark\)\s*\{/g;
  let m;
  while ((m = re.exec(src))) {
    let depth = 1;
    let i = re.lastIndex;
    for (; i < src.length && depth > 0; i++) {
      if (src[i] === '{') depth++;
      else if (src[i] === '}') depth--;
    }
    blocks.push(src.slice(re.lastIndex, i - 1));
  }
  return blocks;
}

// Strip all @media blocks so only top-level (base) rules remain.
function baseOnly(src) {
  let out = '';
  let i = 0;
  while (i < src.length) {
    const at = src.indexOf('@media', i);
    if (at === -1) { out += src.slice(i); break; }
    out += src.slice(i, at);
    let j = src.indexOf('{', at) + 1;
    let depth = 1;
    for (; j < src.length && depth > 0; j++) {
      if (src[j] === '{') depth++;
      else if (src[j] === '}') depth--;
    }
    i = j;
  }
  return out;
}

// Return the body of the LAST rule for `selector` in `src` -- the one that wins
// the cascade when the same selector is declared more than once.
function ruleBody(src, selector) {
  const esc = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const all = [...src.matchAll(new RegExp(`(?:^|[}\\s])${esc}\\s*\\{([^}]*)\\}`, 'g'))];
  return all.length ? all[all.length - 1][1] : null;
}

function decl(body, prop) {
  const m = body && body.match(new RegExp(`(?:^|[;\\s])${prop}\\s*:\\s*([^;]+);`));
  return m ? m[1].trim() : null;
}

// Return the body of each `@media (max-width: ...)` block (mobile overrides).
function mobileBlocks(src) {
  const blocks = [];
  const re = /@media\s*\(max-width:[^)]*\)\s*\{/g;
  let m;
  while ((m = re.exec(src))) {
    let depth = 1;
    let i = re.lastIndex;
    for (; i < src.length && depth > 0; i++) {
      if (src[i] === '{') depth++;
      else if (src[i] === '}') depth--;
    }
    blocks.push(src.slice(re.lastIndex, i - 1));
  }
  return blocks;
}

// Collect `--name: value;` custom properties declared in a rule body.
function customProps(body) {
  const vars = {};
  for (const m of (body || '').matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) vars[m[1]] = m[2].trim();
  return vars;
}

// Resolve var(--x) references against a custom-property map.
function resolve(value, vars) {
  return value && value.replace(/var\((--[\w-]+)\)/g, (_, name) => {
    assert.ok(name in vars, `${name} is not defined`);
    return vars[name];
  });
}

function rgba(value) {
  const m = value && value.match(/^rgba\(\s*(\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\s*\)$/);
  if (!m) return null;
  const [r, g, b, a] = m.slice(1).map(Number);
  return { rgb: `${r},${g},${b}`, a, r, g, b };
}

const base = baseOnly(css);
const dark = darkBlocks(css).join('\n');
const lightVars = customProps(ruleBody(base, ':root'));
const darkVars = { ...lightVars, ...customProps(ruleBody(dark, ':root')) };

const INSERT = '.shortcut-picker-item--insert';
const SESSION = '.session-item.recently-active';

// Effective background of `selector` in a theme: the dark-block rule wins when
// present, otherwise the base rule applies; var() refs resolve per theme.
function themedBackground(selector, theme) {
  const vars = theme === 'dark' ? darkVars : lightVars;
  const darkBody = theme === 'dark' ? ruleBody(dark, selector) : null;
  const value = decl(darkBody, 'background') || decl(ruleBody(base, selector), 'background');
  return resolve(value, vars);
}

test('insert tile fill is shared with the recently-active session row, not copied', () => {
  const insertBg = decl(ruleBody(base, INSERT), 'background');
  const sessionBg = decl(ruleBody(base, SESSION), 'background');
  assert.match(insertBg, /^var\(--active-fill\)$/);
  assert.equal(insertBg, sessionBg, 'both rules should reference the same custom property');
  assert.equal(ruleBody(dark, SESSION), null, 'dark session row should come from the variable, not a literal override');
  assert.equal(decl(ruleBody(dark, INSERT), 'background'), null, 'dark insert tile should come from the variable, not a literal override');
});

test('insert tile resolves to the session row color in both themes', () => {
  for (const theme of ['light', 'dark']) {
    const insertBg = themedBackground(INSERT, theme);
    assert.ok(insertBg, `${theme}: insert tile has no background`);
    assert.equal(insertBg, themedBackground(SESSION, theme), `${theme}: insert tile and session row differ`);
  }
  assert.match(themedBackground(INSERT, 'light'), /^rgba\(37,\s*99,\s*235,\s*0\.08\)$/);
  assert.match(themedBackground(INSERT, 'dark'), /^rgba\(37,\s*99,\s*235,\s*0\.15\)$/);
});

test('insert tile keeps its 2px blue border', () => {
  assert.match(decl(ruleBody(base, INSERT), 'border'), /^2px solid rgba\(59,\s*130,\s*246,\s*0\.8\)$/);
});

test('insert tile hover uses the same blue as its resting fill, only stronger', () => {
  for (const theme of ['light', 'dark']) {
    const rest = rgba(themedBackground(INSERT, theme));
    const hover = rgba(themedBackground(`${INSERT}:hover`, theme));
    assert.ok(rest && hover, `${theme}: resting and hover fills should be rgba`);
    assert.ok(hover.b > hover.r && hover.b > hover.g, `${theme}: hover should be blue`);
    assert.equal(hover.rgb, rest.rgb, `${theme}: hover should not switch hue`);
    assert.ok(hover.a > rest.a, `${theme}: hover alpha ${hover.a} should exceed ${rest.a}`);
  }
});

test('mobile overrides do not replace the insert tile fill', () => {
  for (const block of mobileBlocks(css)) {
    for (const sel of ['.shortcut-picker-item', INSERT]) {
      for (const m of block.matchAll(new RegExp(`(?:^|[}\\s])${sel.replace(/\./g, '\\.')}\\s*\\{([^}]*)\\}`, 'g'))) {
        assert.equal(decl(m[1], 'background'), null, `mobile ${sel} rule must not set a background`);
      }
    }
  }
});

test('base shortcut tile background is unchanged', () => {
  const body = ruleBody(base, '.shortcut-picker-item');
  assert.ok(body, '.shortcut-picker-item rule not found');
  assert.equal(decl(body, 'background'), 'none');
});
