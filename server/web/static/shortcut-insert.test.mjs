import { test } from 'node:test';
import assert from 'node:assert/strict';
import { insertAtCaret } from './shortcut-insert.js';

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
