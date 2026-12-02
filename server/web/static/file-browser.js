/**
 * file-browser.js — Pure functions for the file browser Alpine.js component.
 *
 * Transforms flat file lists (from /api/sessions/:id/filetree) into a nested
 * tree structure for sidebar rendering, supports filtering, and classifies
 * file types for display.
 */

/**
 * Find the longest shared directory prefix among a list of forward-slash paths.
 * Always ends with '/' (or returns '' for empty input).
 */
export function commonPrefix(paths) {
  if (!paths || paths.length === 0) return '';
  if (paths.length === 1) return paths[0].substring(0, paths[0].lastIndexOf('/') + 1);

  let prefix = paths[0];
  for (let i = 1; i < paths.length; i++) {
    while (prefix.length > 0 && !paths[i].startsWith(prefix)) {
      prefix = prefix.substring(0, prefix.lastIndexOf('/'));
    }
  }
  if (prefix && !prefix.endsWith('/')) {
    // The while loop found a shared string trimmed at a '/' boundary, but
    // it may be a false segment match (e.g. /project matching /project-other).
    // Verify prefix + '/' is a valid prefix for all paths before using it;
    // otherwise fall back one level.
    const withSlash = prefix + '/';
    if (paths.every(p => p === prefix || p.startsWith(withSlash))) {
      prefix = withSlash;
    } else {
      prefix = prefix.substring(0, prefix.lastIndexOf('/') + 1);
    }
  }
  return prefix || '/';
}

/**
 * Build a nested tree from a flat array of file entries.
 *
 * Each entry has: { path: string, action?: string, git_status?: string }
 * Returns an array of tree nodes, each shaped:
 *   { name, path, isDir, depth, open, children, action, gitStatus }
 *
 * Directories sort before files; both sorted alphabetically.
 * Directories containing files with git changes are opened by default.
 */
export function buildFileTree(files) {
  if (!files || files.length === 0) return [];

  // Normalize backslashes for cross-platform paths
  const normalized = files.map(f => ({
    ...f,
    _normPath: f.path.replace(/\\/g, '/'),
  }));

  const paths = normalized.map(f => f._normPath);
  const prefix = commonPrefix(paths);

  // Build intermediate object tree
  const root = {};
  for (const file of normalized) {
    const rel = file._normPath.substring(prefix.length).replace(/^\//, '');
    const parts = rel.split('/');
    let node = root;
    for (let i = 0; i < parts.length; i++) {
      if (!node[parts[i]]) node[parts[i]] = {};
      if (i < parts.length - 1) {
        node = node[parts[i]];
      } else {
        node[parts[i]]._file = file;
      }
    }
  }

  // Convert to sorted array structure
  const toArray = (obj, depth, parentPath) => {
    const entries = Object.entries(obj).filter(([k]) => k !== '_file');
    entries.sort(([a, aVal], [b, bVal]) => {
      const aDir = !aVal._file;
      const bDir = !bVal._file;
      if (aDir !== bDir) return aDir ? -1 : 1;
      return a.localeCompare(b);
    });

    const result = [];
    for (const [name, val] of entries) {
      if (val._file) {
        result.push({
          name,
          path: val._file.path,
          action: val._file.action || null,
          gitStatus: val._file.git_status || null,
          isDir: false,
          depth,
          open: false,
          children: [],
        });
      } else {
        const dirPath = parentPath ? parentPath + '/' + name : prefix + name;
        const children = toArray(val, depth + 1, dirPath);
        const hasChanges = children.some(
          c => c.gitStatus || c.action || (c.isDir && c.open)
        );
        result.push({
          name,
          path: dirPath,
          isDir: true,
          depth,
          open: hasChanges,
          children,
          action: null,
          gitStatus: null,
        });
      }
    }
    return result;
  };

  return toArray(root, 0, '');
}

/**
 * Filter a file tree to only show nodes whose name matches the query.
 * Matching is case-insensitive. Parent directories of matching files are
 * included and forced open.
 *
 * Returns a new tree (does not mutate the input).
 */
export function filterFileTree(tree, query) {
  if (!query) return tree;
  const q = query.toLowerCase();

  function filterNodes(nodes) {
    const result = [];
    for (const node of nodes) {
      if (node.isDir) {
        const filteredChildren = filterNodes(node.children);
        if (filteredChildren.length > 0) {
          result.push({ ...node, children: filteredChildren, open: true });
        }
      } else {
        if (node.name.toLowerCase().includes(q)) {
          result.push({ ...node });
        }
      }
    }
    return result;
  }

  return filterNodes(tree);
}

/**
 * Flatten a tree into a list of visible nodes. A node is visible when all of
 * its ancestor directories are open. This is the list that gets rendered in
 * the sidebar.
 */
export function flattenVisibleNodes(tree) {
  if (!tree) return [];
  const result = [];

  function walk(nodes) {
    for (const node of nodes) {
      result.push(node);
      if (node.isDir && node.open && node.children) {
        walk(node.children);
      }
    }
  }

  walk(tree);
  return result;
}

/** Extension -> type category map */
const EXT_MAP = {
  '.go': 'go',
  '.js': 'javascript',
  '.mjs': 'javascript',
  '.cjs': 'javascript',
  '.jsx': 'javascript',
  '.ts': 'typescript',
  '.tsx': 'typescript',
  '.css': 'css',
  '.scss': 'css',
  '.less': 'css',
  '.html': 'html',
  '.htm': 'html',
  '.json': 'json',
  '.yaml': 'yaml',
  '.yml': 'yaml',
  '.toml': 'toml',
  '.md': 'markdown',
  '.mdx': 'markdown',
  '.py': 'python',
  '.rb': 'ruby',
  '.rs': 'rust',
  '.java': 'java',
  '.kt': 'kotlin',
  '.swift': 'swift',
  '.c': 'c',
  '.h': 'c',
  '.cpp': 'cpp',
  '.hpp': 'cpp',
  '.cs': 'csharp',
  '.sh': 'shell',
  '.bash': 'shell',
  '.zsh': 'shell',
  '.sql': 'sql',
  '.xml': 'xml',
  '.svg': 'image',
  '.png': 'image',
  '.jpg': 'image',
  '.jpeg': 'image',
  '.gif': 'image',
  '.webp': 'image',
  '.ico': 'image',
  '.bmp': 'image',
};

/**
 * Determine a file type category from its path, based on extension.
 * Returns a category string like 'go', 'javascript', 'image', etc.
 * Unknown/missing extensions return 'text'.
 */
export function fileTypeFromPath(filePath) {
  if (!filePath) return 'text';
  const lastDot = filePath.lastIndexOf('.');
  const lastSlash = Math.max(filePath.lastIndexOf('/'), filePath.lastIndexOf('\\'));
  if (lastDot <= lastSlash) return 'text'; // no extension, or dot is in directory name
  const ext = filePath.substring(lastDot).toLowerCase();
  return EXT_MAP[ext] || 'text';
}
