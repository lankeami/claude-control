import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  buildQuestionResponse,
  questionHasAnswer,
  needsSubmitButton,
  toggleMultiSelection,
  answerLabel,
  isQuestionOptionSelected,
  newQuestionCard,
  submitQuestionResponse,
  markQuestionCardsCleared,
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

test('answerLabel: single-select returns the stored answer text', () => {
  const msg = { questions: [single(2)], answerTexts: { 0: 'o1' } };
  assert.equal(answerLabel(msg, 0), 'o1');
  assert.equal(answerLabel({ questions: [single(2)], answerTexts: {} }, 0), '');
});

test('isQuestionOptionSelected: single-select compares the selected index', () => {
  const msg = { questions: [single(3)], selectedOptions: { 0: 1 } };
  assert.equal(isQuestionOptionSelected(msg, 0, 1), true);
  assert.equal(isQuestionOptionSelected(msg, 0, 0), false);
  assert.equal(isQuestionOptionSelected({ questions: [single(3)] }, 0, 0), false);
});

test('isQuestionOptionSelected: multi-select checks membership', () => {
  const msg = { questions: [multi(3)], multiSelections: { 0: [0, 2] } };
  assert.equal(isQuestionOptionSelected(msg, 0, 2), true);
  assert.equal(isQuestionOptionSelected(msg, 0, 1), false);
  assert.equal(isQuestionOptionSelected({ questions: [multi(3)] }, 0, 0), false);
});

test('newQuestionCard keeps the tool_use_id so the response is bound to it', () => {
  const card = newQuestionCard('toolu_9', [single(2), multi(3)], 'ts');
  assert.equal(card.role, 'question');
  assert.equal(card.toolUseId, 'toolu_9');
  assert.equal(card.answered, false);
  assert.deepEqual(card.selectedOptions, {});
  assert.deepEqual(card.multiSelections, {});
  assert.deepEqual(card.multiOtherTexts, {});
  card.selectedOptions[0] = 1;
  card.multiSelections[1] = [2];
  assert.equal(buildQuestionResponse(card).tool_use_id, 'toolu_9');
});

test('submitQuestionResponse posts the payload and keeps the card answered on success', async () => {
  const msg = newQuestionCard('t', [multi(3)], 'ts');
  msg.multiSelections[0] = [1];
  let sent;
  const err = await submitQuestionResponse(msg, async (payload) => {
    sent = payload;
    return { ok: true, status: 200, text: async () => '' };
  });
  assert.equal(err, null);
  assert.equal(msg.answered, true);
  assert.deepEqual(sent, { tool_use_id: 't', answers: [{ option_indexes: [1], text: '' }] });
  assert.equal(msg.answerTexts[0], 'o1');
});

for (const status of [409, 500]) {
  test(`submitQuestionResponse re-opens the card on HTTP ${status}`, async () => {
    const msg = newQuestionCard('t', [single(2), single(2)], 'ts');
    msg.selectedOptions = { 0: 0, 1: 1 };
    const err = await submitQuestionResponse(msg, async () => ({
      ok: false,
      status,
      text: async () => 'question is already being answered\n',
    }));
    assert.ok(err instanceof Error);
    assert.equal(err.message, 'question is already being answered');
    assert.equal(msg.answered, false, 'card must be answerable again');
  });
}

test('submitQuestionResponse re-opens the card when the request throws', async () => {
  const msg = newQuestionCard('t', [single(2)], 'ts');
  msg.selectedOptions = { 0: 0 };
  const err = await submitQuestionResponse(msg, async () => {
    throw new Error('offline');
  });
  assert.equal(err.message, 'offline');
  assert.equal(msg.answered, false);
});

test('submitQuestionResponse falls back to the status when the body is empty', async () => {
  const msg = newQuestionCard('t', [single(2)], 'ts');
  msg.selectedOptions = { 0: 0 };
  const err = await submitQuestionResponse(msg, async () => ({ ok: false, status: 502, text: async () => '' }));
  assert.equal(err.message, 'HTTP 502');
});

test('submitQuestionResponse keeps the card locked after a partial delivery', async () => {
  const msg = newQuestionCard('t', [single(2), single(2)], 'ts');
  msg.selectedOptions = { 0: 0, 1: 1 };
  const err = await submitQuestionResponse(msg, async () => ({
    ok: false,
    status: 409,
    headers: { get: (h) => (h.toLowerCase() === 'x-question-partial-delivery' ? '1' : null) },
    text: async () => 'answer partially delivered (pty busy); finish in the terminal\n',
  }));
  assert.ok(err instanceof Error);
  assert.match(err.message, /finish in the terminal/);
  assert.equal(msg.answered, true, 'a retry would replay keys against a dialog that has moved on');
  assert.equal(msg.partiallyDelivered, true);
});

test('submitQuestionResponse keeps the card answered when the question was resolved elsewhere', async () => {
  const msg = newQuestionCard('t', [single(2)], 'ts');
  msg.selectedOptions = { 0: 1 };
  const err = await submitQuestionResponse(msg, async () => ({
    ok: false,
    status: 409,
    headers: { get: (h) => (h.toLowerCase() === 'x-question-resolved' ? '1' : null) },
    text: async () => 'question was already resolved\n',
  }));
  assert.equal(err, null, 'nothing to report: the question is already answered');
  assert.equal(msg.answered, true, 'a resolved question must not reopen');
  assert.ok(!msg.partiallyDelivered);
});

test('markQuestionCardsCleared answers open cards and clears the partial warning', () => {
  const open = newQuestionCard('a', [single(2)], 'ts');
  const partial = { ...newQuestionCard('b', [single(2)], 'ts'), answered: true, partiallyDelivered: true };
  const other = { role: 'assistant', text: 'hi' };
  markQuestionCardsCleared([other, open, partial]);
  assert.equal(open.answered, true);
  assert.equal(partial.answered, true);
  assert.equal(partial.partiallyDelivered, false);
  assert.equal(other.answered, undefined);
});
