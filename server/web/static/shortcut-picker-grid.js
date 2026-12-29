// Shortcut picker grid shape (#404): as close to square as possible, leaning
// taller than wide when n is not a perfect square.
//   rows = ceil(sqrt(n)), cols = ceil(n / rows)
export function shortcutGridDims(n) {
  const count = Math.floor(Number(n));
  if (!Number.isFinite(count) || count <= 0) return { rows: 0, cols: 0 };
  const rows = Math.ceil(Math.sqrt(count));
  return { rows, cols: Math.ceil(count / rows) };
}

if (typeof window !== 'undefined') {
  window._ccShortcutGridDims = shortcutGridDims;
}
