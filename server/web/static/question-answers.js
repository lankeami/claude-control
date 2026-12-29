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
  };
}
