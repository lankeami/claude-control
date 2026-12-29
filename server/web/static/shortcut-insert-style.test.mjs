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

function ruleBody(src, selector) {
  const esc = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const m = src.match(new RegExp(`(?:^|[}\\s])${esc}\\s*\\{([^}]*)\\}`));
  return m ? m[1] : null;
}

function decl(body, prop) {
  const m = body && body.match(new RegExp(`(?:^|[;\\s])${prop}\\s*:\\s*([^;]+);`));
  return m ? m[1].trim() : null;
}

function blueAlpha(value) {
  const m = value && value.match(/rgba\(\s*(\d+),\s*(\d+),\s*(\d+),\s*([\d.]+)\s*\)/);
  if (!m) return null;
  const [r, g, b, a] = m.slice(1).map(Number);
  assert.ok(b > r && b > g, `${value} should be blue`);
  return a;
}

const base = baseOnly(css);
const dark = darkBlocks(css).join('\n');

const LIGHT_FILL = 0.08;
const DARK_FILL = 0.15;

test('base insert tile has a light blue fill and keeps its 2px blue border', () => {
  const body = ruleBody(base, '.shortcut-picker-item--insert');
  assert.ok(body, '.shortcut-picker-item--insert rule not found');
  assert.match(decl(body, 'background'), /^rgba\(37,\s*99,\s*235,\s*0\.08\)$/);
  assert.match(decl(body, 'border'), /^2px solid rgba\(59,\s*130,\s*246,\s*0\.8\)$/);
});

test('dark mode insert tile uses the stronger 0.15 blue fill', () => {
  const body = ruleBody(dark, '.shortcut-picker-item--insert');
  assert.ok(body, 'dark-mode .shortcut-picker-item--insert rule not found');
  assert.match(decl(body, 'background'), /^rgba\(37,\s*99,\s*235,\s*0\.15\)$/);
});

test('insert tile hover is a stronger blue than its resting fill in both themes', () => {
  const lightHover = decl(ruleBody(base, '.shortcut-picker-item--insert:hover'), 'background');
  const lightA = blueAlpha(lightHover);
  assert.ok(lightA !== null, 'light hover background should be a blue rgba');
  assert.ok(lightA > LIGHT_FILL, `light hover alpha ${lightA} should exceed ${LIGHT_FILL}`);

  const darkHover = decl(ruleBody(dark, '.shortcut-picker-item--insert:hover'), 'background');
  const darkA = blueAlpha(darkHover);
  assert.ok(darkA !== null, 'dark hover background should be a blue rgba');
  assert.ok(darkA > DARK_FILL, `dark hover alpha ${darkA} should exceed ${DARK_FILL}`);
});

test('base shortcut tile background is unchanged', () => {
  const body = ruleBody(base, '.shortcut-picker-item');
  assert.ok(body, '.shortcut-picker-item rule not found');
  assert.equal(decl(body, 'background'), 'none');
});
