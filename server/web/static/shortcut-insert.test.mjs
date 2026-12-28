import { test } from 'node:test';
import assert from 'node:assert/strict';
import { insertAtCaret, rememberedCaret } from './shortcut-insert.js';

test('empty textarea: inserts value with no leading space', () => {
  assert.deepEqual(insertAtCaret('', 0, 'hello'), { text: 'hello', caret: 5 });
});

test('caret at end after non-space: adds leading space', () => {
  assert.deepEqual(insertAtCaret('fix', 3, 'tests'), { text: 'fix tests', caret: 9 });
});

test('caret mid-word: adds spaces on both sides', () => {
  assert.deepEqual(insertAtCaret('abcd', 2, 'X'), { text: 'ab X cd', caret: 4 });
});

test('caret next to existing whitespace: no extra space', () => {
  assert.deepEqual(insertAtCaret('foo  bar', 4, 'X'), { text: 'foo X bar', caret: 5 });
  assert.deepEqual(insertAtCaret('foo ', 4, 'X'), { text: 'foo X', caret: 5 });
});

test('caret at start before text: adds trailing space only', () => {
  assert.deepEqual(insertAtCaret('world', 0, 'hello'), { text: 'hello world', caret: 5 });
});

test('unknown caret (null/undefined/out of range): appends to end', () => {
  assert.deepEqual(insertAtCaret('fix', null, 'it'), { text: 'fix it', caret: 6 });
  assert.deepEqual(insertAtCaret('fix', undefined, 'it'), { text: 'fix it', caret: 6 });
  assert.deepEqual(insertAtCaret('fix', 99, 'it'), { text: 'fix it', caret: 6 });
  assert.deepEqual(insertAtCaret('fix', -1, 'it'), { text: 'fix it', caret: 6 });
});

test('three chained inserts produce values in order', () => {
  let s = { text: '', caret: null };
  for (const v of ['one', 'two', 'three']) s = insertAtCaret(s.text, s.caret, v);
  assert.deepEqual(s, { text: 'one two three', caret: 13 });
});

test('null/undefined text treated as empty', () => {
  assert.deepEqual(insertAtCaret(undefined, 0, 'x'), { text: 'x', caret: 1 });
});

test('rememberedCaret: returns the saved position when the text is unchanged', () => {
  assert.equal(rememberedCaret({ pos: 3, text: 'abcdef' }, 'abcdef'), 3);
});

test('rememberedCaret: stale snapshot (text changed since capture) is ignored', () => {
  // e.g. caret saved at 9 in an old draft, then the draft was sent and the
  // prompt refilled programmatically (voice, slash command) without a blur.
  assert.equal(rememberedCaret({ pos: 9, text: 'refactor the auth module' }, 'please review the diff'), null);
  assert.equal(rememberedCaret({ pos: 2, text: 'abc' }, ''), null);
});

test('rememberedCaret: missing snapshot returns null', () => {
  assert.equal(rememberedCaret(null, 'abc'), null);
  assert.equal(rememberedCaret(undefined, 'abc'), null);
});

test('stale snapshot + insert appends instead of splitting a word', () => {
  const text = 'please review the diff';
  const res = insertAtCaret(text, rememberedCaret({ pos: 9, text: 'refactor the auth module' }, text), 'X');
  assert.equal(res.text, 'please review the diff X');
});
