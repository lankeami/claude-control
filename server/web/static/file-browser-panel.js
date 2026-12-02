/**
 * file-browser-panel.js — Pure functions for the standalone file browser panel.
 *
 * The file browser panel lets users browse any directory on the host,
 * independent of sessions. It fetches from /api/filebrowser and
 * /api/filebrowser/content.
 */

/**
 * Format a file size in bytes to a human-readable string.
 * Uses binary prefixes: B, KB, MB, GB, TB.
 */
export function formatFileSize(bytes) {
  if (bytes == null || bytes < 0) return '—';
  if (bytes === 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  let size = bytes;
  while (size >= 1024 && i < units.length - 1) {
    size /= 1024;
    i++;
  }
  // Show decimals only when >= KB
  if (i === 0) return size + ' B';
  return size.toFixed(1).replace(/\.0$/, '') + ' ' + units[i];
}

/**
 * Format an RFC3339 timestamp to a relative or short date string.
 * "just now" for < 1 min, "Xm ago" for < 1 hr, "Xh ago" for < 24hr,
 * otherwise a short date like "Dec 2, 2026".
 */
export function formatModifiedTime(isoString) {
  if (!isoString) return '—';
  const date = new Date(isoString);
  if (isNaN(date.getTime())) return '—';

  const now = Date.now();
  const diff = now - date.getTime();

  if (diff < 60_000) return 'just now';
  if (diff < 3_600_000) return Math.floor(diff / 60_000) + 'm ago';
  if (diff < 86_400_000) return Math.floor(diff / 3_600_000) + 'h ago';

  return date.toLocaleDateString('en-US', {
    month: 'short', day: 'numeric', year: 'numeric'
  });
}

/**
 * Build an array of breadcrumb segments from an absolute path.
 * Each entry has { label, path } where path is the full path up to that segment.
 * The root is represented as { label: '/', path: '/' }.
 */
export function buildBreadcrumbs(absolutePath) {
  if (!absolutePath) return [];
  // Normalize separators
  const p = absolutePath.replace(/\\/g, '/');
  const parts = p.split('/').filter(Boolean);

  const crumbs = [{ label: '/', path: '/' }];
  let current = '';
  for (const part of parts) {
    current += '/' + part;
    crumbs.push({ label: part, path: current });
  }
  return crumbs;
}

/**
 * Determine the highlight.js language hint from a file path extension.
 * Returns a language string for hljs, or '' for unknown/text.
 */
export function languageFromPath(filePath) {
  if (!filePath) return '';
  const lastDot = filePath.lastIndexOf('.');
  const lastSlash = Math.max(filePath.lastIndexOf('/'), filePath.lastIndexOf('\\'));
  if (lastDot <= lastSlash) return ''; // no extension

  const ext = filePath.substring(lastDot + 1).toLowerCase();
  const map = {
    'js': 'javascript', 'mjs': 'javascript', 'cjs': 'javascript', 'jsx': 'javascript',
    'ts': 'typescript', 'tsx': 'typescript',
    'go': 'go',
    'py': 'python',
    'rb': 'ruby',
    'rs': 'rust',
    'java': 'java',
    'kt': 'kotlin',
    'swift': 'swift',
    'c': 'c', 'h': 'c',
    'cpp': 'cpp', 'hpp': 'cpp', 'cc': 'cpp',
    'cs': 'csharp',
    'css': 'css', 'scss': 'scss', 'less': 'less',
    'html': 'xml', 'htm': 'xml', 'xml': 'xml', 'svg': 'xml',
    'json': 'json',
    'yaml': 'yaml', 'yml': 'yaml',
    'toml': 'ini',
    'md': 'markdown', 'mdx': 'markdown',
    'sh': 'bash', 'bash': 'bash', 'zsh': 'bash',
    'sql': 'sql',
    'dockerfile': 'dockerfile',
    'makefile': 'makefile',
    'r': 'r',
    'lua': 'lua',
    'php': 'php',
    'pl': 'perl', 'pm': 'perl',
    'ex': 'elixir', 'exs': 'elixir',
    'erl': 'erlang',
    'hs': 'haskell',
    'ml': 'ocaml',
    'scala': 'scala',
    'groovy': 'groovy',
    'tf': 'hcl',
    'proto': 'protobuf',
  };
  return map[ext] || '';
}

/**
 * Determine the icon character for a file entry.
 * Directories get a folder icon; files get a type-based icon.
 */
export function fileIcon(entry) {
  if (!entry) return '';
  if (entry.is_dir) return '📁'; // folder emoji
  // Use a document icon for files
  return '📄'; // page emoji
}
