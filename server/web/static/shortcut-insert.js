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

// Returns the caret position from a `{ pos, text }` snapshot (taken on blur or
// after an insert), but only if the prompt text is unchanged since the
// snapshot. Programmatic fills (send, voice, slash commands) change the text
// without a blur, so an older position would point into unrelated text.
export function rememberedCaret(snapshot, text) {
  if (!snapshot || snapshot.text !== (text == null ? '' : String(text))) return null;
  return snapshot.pos;
}

if (typeof window !== 'undefined') {
  window._ccInsertAtCaret = insertAtCaret;
  window._ccRememberedCaret = rememberedCaret;
}
