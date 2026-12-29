/**
 * Question answers — builds the /question-respond payload for an
 * AskUserQuestion card and tracks multi-select choices.
 *
 * The server binds the response to the pending question by tool_use_id and
 * decides multi-select handling from its own stored copy of the question, so
 * the payload only carries the selections:
 *   - single-select: { option_index, text }  (-1 = "Other" with text)
 *   - multi-select:  { option_indexes, text } (text = optional "Other")
 *
 * Dual-mode: ESM export for tests/Node.js, browser global for app.js.
 */
function sortedSelections(msg, qi) {
  return [...((msg.multiSelections || {})[qi] || [])].sort((a, b) => a - b);
}

function otherText(msg, qi) {
  return ((msg.multiOtherTexts || {})[qi] || '').trim();
}

export function toggleMultiSelection(msg, qi, oi) {
  if (!msg.multiSelections) msg.multiSelections = {};
  const cur = msg.multiSelections[qi] || [];
  msg.multiSelections[qi] = cur.includes(oi) ? cur.filter((i) => i !== oi) : [...cur, oi];
}

export function questionHasAnswer(msg, qi) {
  const q = (msg.questions || [])[qi];
  if (!q) return false;
  if (q.multiSelect) return sortedSelections(msg, qi).length > 0 || otherText(msg, qi) !== '';
  return (msg.selectedOptions || {})[qi] !== undefined;
}

export function needsSubmitButton(msg) {
  const qs = msg.questions || [];
  return qs.length > 1 || qs.some((q) => q.multiSelect);
}

export function answerLabel(msg, qi) {
  const q = (msg.questions || [])[qi];
  if (!q || !q.multiSelect) return (msg.answerTexts || {})[qi] || '';
  const labels = sortedSelections(msg, qi).map((i) => (q.options[i] || {}).label || '');
  const other = otherText(msg, qi);
  if (other) labels.push(other);
  return labels.join(', ');
}

export function isQuestionOptionSelected(msg, qi, oi) {
  const q = (msg.questions || [])[qi];
  if (q && q.multiSelect) return ((msg.multiSelections || {})[qi] || []).includes(oi);
  return (msg.selectedOptions || {})[qi] === oi;
}

/**
 * The chat message for a question card. Every path that surfaces a question
 * goes through this, so the card always carries the tool_use_id the server
 * requires to accept an answer.
 */
export function newQuestionCard(toolUseId, questions, timestamp) {
  return {
    id: 'question-' + Date.now(),
    role: 'question',
    toolUseId,
    answered: false,
    selectedOptions: {},
    answerTexts: {},
    multiSelections: {},
    multiOtherTexts: {},
    questions,
    timestamp,
  };
}

/**
 * Marks the card answered and posts its response via post(payload), which
 * must resolve to a fetch-like Response. On any failure (non-2xx, e.g. a 409
 * when delivery was aborted, or a network error) the card is re-opened so the
 * user can answer again. Resolves to null on success, else the Error.
 */
export async function submitQuestionResponse(msg, post) {
  msg.answered = true;
  if (!msg.answerTexts) msg.answerTexts = {};
  (msg.questions || []).forEach((q, qi) => {
    if (q.multiSelect) msg.answerTexts[qi] = answerLabel(msg, qi);
  });
  try {
    const resp = await post(buildQuestionResponse(msg));
    if (!resp.ok) {
      const err = new Error((await resp.text()).trim() || `HTTP ${resp.status}`);
      // Some keys already reached the TUI: the server keeps the question
      // claimed, so the card stays locked and the user finishes in the terminal.
      err.partial = resp.headers?.get?.('X-Question-Partial-Delivery') === '1';
      // The question no longer exists (answered in the TUI or superseded):
      // the card stays answered and there is nothing to report.
      if (resp.headers?.get?.('X-Question-Resolved') === '1') return null;
      throw err;
    }
    return null;
  } catch (e) {
    if (e.partial) {
      msg.partiallyDelivered = true;
    } else {
      msg.answered = false;
    }
    return e;
  }
}

// markQuestionCardsCleared handles a question_cleared event: every open card
// is answered, and a partial-delivery warning is dropped because the user has
// finished in the terminal.
export function markQuestionCardsCleared(messages) {
  for (const m of messages || []) {
    if (m.role !== 'question') continue;
    m.answered = true;
    m.partiallyDelivered = false;
  }
}

export function buildQuestionResponse(msg) {
  const answers = (msg.questions || []).map((q, qi) => {
    if (q.multiSelect) {
      return { option_indexes: sortedSelections(msg, qi), text: otherText(msg, qi) };
    }
    const sel = (msg.selectedOptions || {})[qi];
    return { option_index: sel, text: sel === -1 ? (msg.answerTexts || {})[qi] || '' : '' };
  });
  return { tool_use_id: msg.toolUseId, answers };
}

if (typeof window !== 'undefined') {
  window._ccQuestionAnswers = {
    buildQuestionResponse,
    questionHasAnswer,
    needsSubmitButton,
    toggleMultiSelection,
    answerLabel,
    isQuestionOptionSelected,
    newQuestionCard,
    submitQuestionResponse,
    markQuestionCardsCleared,
  };
}
