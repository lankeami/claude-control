import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const appJs = readFileSync(join(dir, 'app.js'), 'utf8');

// --- Extract real methods from app.js for behavioral tests -----------------
// Same approach as pr-branch-switch.test.mjs: slice the method source out of
// the checked-in app.js and eval it (test-only, our own source, not input).

function extractMethod(signature) {
  const start = appJs.indexOf(signature);
  assert.ok(start !== -1, `method ${signature} exists in app.js`);
  const end = appJs.indexOf('\n    },', start);
  assert.ok(end !== -1, `method ${signature} terminates`);
  return appJs.slice(start, end + '\n    }'.length);
}

// selectSession is async — turn the method shorthand into a function expression.
function extractSelectSession() {
  const src = extractMethod('async selectSession(id) {');
  // eslint-disable-next-line no-eval
  return eval('(' + src.replace('async selectSession', 'async function selectSession') + ')');
}

// startSessionSSE references EventSource and fetch as free identifiers;
// inject fakes lexically so the eval'd code resolves them.
class FakeEventSource {
  constructor(url) {
    this.url = url;
    this.onmessage = null;
    this.onerror = null;
  }
  close() {}
}

const fakeFetch = () => Promise.resolve({ json: () => Promise.resolve({}) });

function extractStartSessionSSE() {
  const src = extractMethod('startSessionSSE(sessionId) {');
  // eslint-disable-next-line no-eval
  const factory = eval('(function (EventSource, fetch) { return function ' + src + '; })');
  return factory(FakeEventSource, fakeFetch);
}

// A mock Alpine component context: real data properties, and a Proxy that
// supplies a no-op function for every method selectSession / the SSE handler
// calls that we don't care about.
function makeCtx(sessions) {
  const base = {
    sessions,
    selectedSessionId: null,
    sessionModel: null,
    sessionCost: null,
    sessionSSE: null,
    workflowRunSSE: null,
    voiceChatActive: false,
    apiKey: 'test-key',
    chatMessages: [],
    sseReconnectAttempts: 0,
    startSessionSSE: extractStartSessionSSE(),
  };
  return new Proxy(base, {
    get(target, prop) {
      if (prop in target) return target[prop];
      if (prop === '$nextTick') return () => {};
      return () => {};
    },
    set(target, prop, value) {
      target[prop] = value;
      return true;
    },
  });
}

const selectSession = extractSelectSession();

function fire(ctx, payload) {
  assert.ok(ctx.sessionSSE, 'session SSE connection was opened');
  assert.equal(typeof ctx.sessionSSE.onmessage, 'function', 'SSE onmessage handler was installed');
  ctx.sessionSSE.onmessage({ data: JSON.stringify(payload) });
}

// --- Seeding on selection ---------------------------------------------------

test('selecting a managed session with a stored model seeds sessionModel immediately', async () => {
  const ctx = makeCtx([
    { id: 's1', mode: 'managed', model: 'claude-opus-4-5', activity_state: 'idle' },
  ]);
  await selectSession.call(ctx, 's1');
  assert.equal(ctx.sessionModel, 'claude-opus-4-5',
    'sessionModel should be seeded from the session record before any SSE event');
});

test('selecting a session whose stored model is empty leaves sessionModel null', async () => {
  const ctx = makeCtx([
    { id: 's1', mode: 'managed', model: '', activity_state: 'idle' },
  ]);
  await selectSession.call(ctx, 's1');
  assert.equal(ctx.sessionModel, null,
    'empty stored model must not populate sessionModel (chip stays hidden)');
});

test('selecting a session with no model field leaves sessionModel null', async () => {
  const ctx = makeCtx([
    { id: 's1', mode: 'managed', activity_state: 'idle' },
  ]);
  await selectSession.call(ctx, 's1');
  assert.equal(ctx.sessionModel, null,
    'missing stored model must not populate sessionModel');
});

test('switching sessions re-seeds sessionModel from the newly selected session', async () => {
  const ctx = makeCtx([
    { id: 's1', mode: 'managed', model: 'claude-opus-4-5', activity_state: 'idle' },
    { id: 's2', mode: 'managed', model: 'claude-sonnet-4-5', activity_state: 'idle' },
  ]);
  await selectSession.call(ctx, 's1');
  await selectSession.call(ctx, 's2');
  assert.equal(ctx.sessionModel, 'claude-sonnet-4-5',
    'sessionModel should track the newly selected session, not the previous one');
});

// --- SSE events override the seeded value -----------------------------------

test('a subsequent SSE system/init event overrides the seeded model', async () => {
  const ctx = makeCtx([
    { id: 's1', mode: 'managed', model: 'claude-opus-4-5', activity_state: 'working' },
  ]);
  await selectSession.call(ctx, 's1');
  assert.equal(ctx.sessionModel, 'claude-opus-4-5', 'seeded from the session record first');
  fire(ctx, { type: 'system', subtype: 'init', model: 'claude-opus-4-6' });
  assert.equal(ctx.sessionModel, 'claude-opus-4-6',
    'the live system/init model is authoritative and overrides the seed');
});

test('a subsequent SSE model_selected event overrides the seeded model', async () => {
  const ctx = makeCtx([
    { id: 's1', mode: 'managed', model: 'claude-opus-4-5', activity_state: 'working' },
  ]);
  await selectSession.call(ctx, 's1');
  assert.equal(ctx.sessionModel, 'claude-opus-4-5', 'seeded from the session record first');
  fire(ctx, { type: 'model_selected', model: 'claude-haiku-4-5' });
  assert.equal(ctx.sessionModel, 'claude-haiku-4-5',
    'the routed model_selected value is authoritative and overrides the seed');
});
