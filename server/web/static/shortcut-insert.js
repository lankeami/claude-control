// Inserts `value` into `text` at `caret`, padding with a single space on
// either side when the neighbouring character is not whitespace.
// An unknown/out-of-range caret appends to the end.
// Returns { text, caret } where caret sits right after the inserted value.
export function insertAtCaret(text, caret, value) {
  const src = text == null ? '' : String(text);
  const val = value == null ? '' : String(value);
  const pos = Number.isInteger(caret) && caret >= 0 && caret <= src.length ? caret : src.length;
  const before = src.slice(0, pos);
  const after = src.slice(pos);
  const lead = before.length > 0 && !/\s$/.test(before) ? ' ' : '';
  const trail = after.length > 0 && !/^\s/.test(after) ? ' ' : '';
  const inserted = lead + val;
  return { text: before + inserted + trail + after, caret: before.length + inserted.length };
}

if (typeof window !== 'undefined') {
  window._ccInsertAtCaret = insertAtCaret;
}
