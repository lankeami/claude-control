import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { narrationFromSSE, narrationFromHistory } from './narration-render.js';

const dir = dirname(fileURLToPath(import.meta.url));
const html = readFileSync(join(dir, 'index.html'), 'utf8');
const appJs = readFileSync(join(dir, 'app.js'), 'utf8');
const css = readFileSync(join(dir, 'style.css'), 'utf8');

// --- narrationFromSSE: live SSE event -> chat message ---

test('SSE narration event with thinking source maps to a narration chat message', () => {
  const msg = narrationFromSSE({ type: 'narration', source: 'thinking', text: 'I should check the config first' });
  assert.ok(msg, 'should produce a message');
  assert.equal(msg.role, 'narration');
  assert.equal(msg.msg_type, 'narration');
  assert.equal(msg.source, 'thinking');
  assert.equal(msg.content, 'I should check the config first');
  assert.ok(msg.timestamp, 'should carry a timestamp');
});

test('SSE narration event with tool_intent source maps correctly', () => {
  const msg = narrationFromSSE({ type: 'narration', source: 'tool_intent', text: 'List files in current directory' });
  assert.equal(msg.source, 'tool_intent');
  assert.equal(msg.content, 'List files in current directory');
});

test('SSE narration accepts content field as fallback for text', () => {
  const msg = narrationFromSSE({ type: 'narration', source: 'thinking', content: 'fallback text' });
  assert.equal(msg.content, 'fallback text');
});

test('SSE narration preserves server timestamp when present', () => {
  const msg = narrationFromSSE({ type: 'narration', source: 'thinking', text: 'x', timestamp: '2026-12-11T10:00:00Z' });
  assert.equal(msg.timestamp, '2026-12-11T10:00:00Z');
});

test('non-narration SSE events return null', () => {
  assert.equal(narrationFromSSE({ type: 'assistant', message: {} }), null);
  assert.equal(narrationFromSSE({ type: 'heartbeat' }), null);
  assert.equal(narrationFromSSE(null), null);
  assert.equal(narrationFromSSE(undefined), null);
});

test('narration SSE event with no text returns null (nothing to render)', () => {
  assert.equal(narrationFromSSE({ type: 'narration', source: 'thinking' }), null);
  assert.equal(narrationFromSSE({ type: 'narration', source: 'thinking', text: '' }), null);
});

// --- narrationFromHistory: /messages history row -> chat message ---

test('history row with role narration maps to a narration chat message', () => {
  const msg = narrationFromHistory({ role: 'narration', content: 'Reading server/main.go', created_at: '2026-12-11T09:00:00Z' });
  assert.ok(msg);
  assert.equal(msg.role, 'narration');
  assert.equal(msg.msg_type, 'narration');
  assert.equal(msg.content, 'Reading server/main.go');
  assert.equal(msg.timestamp, '2026-12-11T09:00:00Z');
});

test('history row with msg_type narration is recognized even with another role', () => {
  const msg = narrationFromHistory({ role: 'assistant', msg_type: 'narration', content: 'thinking...', created_at: '2026-12-11T09:00:00Z' });
  assert.ok(msg);
  assert.equal(msg.role, 'narration');
});

test('history row with JSON-encoded narration content extracts text and source', () => {
  const content = JSON.stringify({ source: 'tool_intent', text: 'Run go tests' });
  const msg = narrationFromHistory({ role: 'narration', content, created_at: '2026-12-11T09:00:00Z' });
  assert.equal(msg.content, 'Run go tests');
  assert.equal(msg.source, 'tool_intent');
});

test('non-narration history rows return null', () => {
  assert.equal(narrationFromHistory({ role: 'assistant', content: 'hi', created_at: 'x' }), null);
  assert.equal(narrationFromHistory({ role: 'user', content: 'hi', created_at: 'x' }), null);
  assert.equal(narrationFromHistory(null), null);
});

test('narration history row with empty content returns null', () => {
  assert.equal(narrationFromHistory({ role: 'narration', content: '', created_at: 'x' }), null);
});

// --- index.html template wiring ---

test('index.html loads the narration-render module', () => {
  assert.match(html, /<script type="module" src="\/narration-render\.js"><\/script>/,
    'narration-render.js must be loaded as a module script');
});

test('index.html has a dedicated narration template', () => {
  assert.match(html, /x-if="msg\.role === 'narration'"/,
    'chat loop needs a template branch for narration messages');
});

test('narration template renders a dimmed narration-msg element', () => {
  const tplStart = html.indexOf(`x-if="msg.role === 'narration'"`);
  assert.ok(tplStart > -1, 'narration template must exist');
  const tplEnd = html.indexOf('</template>', tplStart);
  const tpl = html.slice(tplStart, tplEnd);
  assert.match(tpl, /narration-msg/, 'narration entry should use the narration-msg class');
  assert.match(tpl, /x-text="msg\.content"/, 'narration entry should render msg.content as text');
});

test('catch-all chat bubble excludes narration messages', () => {
  const catchAll = html.indexOf(`msg.role !== 'question_stuck'`);
  assert.ok(catchAll > -1, 'catch-all bubble guard must exist');
  const guardLine = html.slice(html.lastIndexOf('<template', catchAll), html.indexOf('>', catchAll));
  assert.match(guardLine, /msg\.role !== 'narration'/,
    'catch-all bubble must not render narration messages (they have their own template)');
});

// --- style.css: dimmed/secondary styling ---

test('style.css styles narration-msg as dimmed/secondary text', () => {
  assert.match(css, /\.narration-msg\s*\{/, 'style.css must define .narration-msg');
  const block = css.slice(css.indexOf('.narration-msg'));
  const rule = block.slice(0, block.indexOf('}'));
  assert.match(rule, /var\(--text-muted\)/, 'narration should use the muted text color');
});

// --- app.js wiring: live SSE and history load ---

test('app.js handles narration SSE events', () => {
  assert.match(appJs, /data\.type === 'narration'/,
    'sessionSSE onmessage must branch on narration events');
  assert.match(appJs, /_ccNarrationFromSSE/,
    'app.js should delegate SSE narration mapping to the tested module');
});

test('app.js includes narration rows when loading managed message history', () => {
  assert.match(appJs, /_ccNarrationFromHistory/,
    'fetchManagedMessages should map narration history rows via the tested module');
  assert.match(appJs, /m\.role === 'narration'/,
    'fetchManagedMessages filter must let narration rows through');
});
