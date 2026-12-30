import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

// A permission_cleared SSE event (the controller dismissed the relayed
// permission dialog, #414) must remove the Allow/Deny card.
const dir = dirname(fileURLToPath(import.meta.url));
const app = readFileSync(join(dir, 'app.js'), 'utf8');

const onmessage = app.slice(app.indexOf('this.sessionSSE.onmessage = (event) => {'));
const branchMatch = onmessage.match(/if \(data\.type === 'permission_cleared'\) \{([\s\S]*?)\n\s*\}\n/);

test('the session SSE handler has a permission_cleared branch', () => {
  assert.ok(branchMatch, 'permission_cleared branch missing from sessionSSE.onmessage');
});

test('permission_cleared drops the pending Allow/Deny card', () => {
  const ctx = { pendingPermission: { tool_name: 'Bash', description: 'run ls' } };
  const run = new Function('data', branchMatch[1]);
  run.call(ctx, { type: 'permission_cleared' });
  assert.equal(ctx.pendingPermission, null);
});

test('permission_cleared returns before the generic event handling', () => {
  assert.match(branchMatch[1], /\breturn;/);
  const branchIdx = onmessage.indexOf("data.type === 'permission_cleared'");
  const resetIdx = onmessage.indexOf('this.resetStalenessTimer();');
  assert.ok(branchIdx !== -1 && resetIdx !== -1 && branchIdx < resetIdx,
    'permission_cleared must be handled before the timers reset and other event types');
});
