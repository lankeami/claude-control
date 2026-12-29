import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  buildQuestionResponse,
  questionHasAnswer,
  needsSubmitButton,
  toggleMultiSelection,
  answerLabel,
} from './question-answers.js';

const single = (n) => ({ question: 's', options: Array.from({ length: n }, (_, i) => ({ label: 'o' + i })) });
const multi = (n) => ({ ...single(n), multiSelect: true });

test('response carries the tool_use_id of the card', () => {
  const msg = { toolUseId: 'toolu_1', questions: [single(2)], selectedOptions: { 0: 1 }, answerTexts: {} };
  assert.deepEqual(buildQuestionResponse(msg), {
    tool_use_id: 'toolu_1',
    answers: [{ option_index: 1, text: '' }],
  });
});

test('single-select Other sends -1 with its text', () => {
  const msg = { toolUseId: 't', questions: [single(2)], selectedOptions: { 0: -1 }, answerTexts: { 0: 'mine' } };
  assert.deepEqual(buildQuestionResponse(msg).answers, [{ option_index: -1, text: 'mine' }]);
});

test('multi-select sends every selected option, sorted, plus Other text', () => {
  const msg = {
    toolUseId: 't',
    questions: [single(3), multi(4)],
    selectedOptions: { 0: 2 },
    answerTexts: {},
    multiSelections: { 1: [3, 0] },
    multiOtherTexts: { 1: '  extra ' },
  };
  assert.deepEqual(buildQuestionResponse(msg).answers, [
    { option_index: 2, text: '' },
    { option_indexes: [0, 3], text: 'extra' },
  ]);
});

test('toggleMultiSelection adds and removes', () => {
  const msg = { multiSelections: {} };
  toggleMultiSelection(msg, 0, 2);
  toggleMultiSelection(msg, 0, 1);
  assert.deepEqual(msg.multiSelections[0], [2, 1]);
  toggleMultiSelection(msg, 0, 2);
  assert.deepEqual(msg.multiSelections[0], [1]);
});

test('questionHasAnswer: multi-select needs an option or Other text', () => {
  const msg = { questions: [multi(2)], selectedOptions: {}, multiSelections: {}, multiOtherTexts: {} };
  assert.equal(questionHasAnswer(msg, 0), false);
  msg.multiOtherTexts[0] = '   ';
  assert.equal(questionHasAnswer(msg, 0), false);
  msg.multiOtherTexts[0] = 'x';
  assert.equal(questionHasAnswer(msg, 0), true);
  msg.multiOtherTexts[0] = '';
  msg.multiSelections[0] = [1];
  assert.equal(questionHasAnswer(msg, 0), true);
});

test('questionHasAnswer: single-select needs a selection', () => {
  const msg = { questions: [single(2)], selectedOptions: {} };
  assert.equal(questionHasAnswer(msg, 0), false);
  msg.selectedOptions[0] = 0;
  assert.equal(questionHasAnswer(msg, 0), true);
});

test('a lone single-select question auto-submits; anything multi needs the button', () => {
  assert.equal(needsSubmitButton({ questions: [single(2)] }), false);
  assert.equal(needsSubmitButton({ questions: [multi(2)] }), true);
  assert.equal(needsSubmitButton({ questions: [single(2), single(2)] }), true);
});

test('answerLabel joins multi-select labels', () => {
  const msg = { questions: [multi(3)], multiSelections: { 0: [2, 0] }, multiOtherTexts: { 0: 'x' } };
  assert.equal(answerLabel(msg, 0), 'o0, o2, x');
});
