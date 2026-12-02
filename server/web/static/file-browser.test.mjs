import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  buildFileTree,
  commonPrefix,
  filterFileTree,
  flattenVisibleNodes,
  fileTypeFromPath,
} from './file-browser.js';

// --- buildFileTree -----------------------------------------------------------
// Transforms a flat list of file entries (from the /filetree API) into a nested
// tree of directories and files, suitable for rendering in a sidebar.

test('buildFileTree: empty input returns empty array', () => {
  assert.deepEqual(buildFileTree([]), []);
  assert.deepEqual(buildFileTree(null), []);
  assert.deepEqual(buildFileTree(undefined), []);
});

test('buildFileTree: single file produces one leaf node', () => {
  const files = [{ path: '/home/user/project/main.go', action: 'edit', git_status: 'M' }];
  const tree = buildFileTree(files);
  assert.equal(tree.length, 1);
  assert.equal(tree[0].name, 'main.go');
  assert.equal(tree[0].isDir, false);
  assert.equal(tree[0].action, 'edit');
  assert.equal(tree[0].gitStatus, 'M');
  assert.equal(tree[0].depth, 0);
});

test('buildFileTree: files in subdirectories create nested structure', () => {
  const files = [
    { path: '/project/src/main.go' },
    { path: '/project/src/util.go' },
    { path: '/project/README.md' },
  ];
  const tree = buildFileTree(files);
  // Root level: src/ directory and README.md
  assert.equal(tree.length, 2);
  // Directories sort before files
  const srcDir = tree.find(n => n.name === 'src');
  assert.ok(srcDir, 'src directory should exist');
  assert.equal(srcDir.isDir, true);
  assert.equal(srcDir.children.length, 2);
  const readme = tree.find(n => n.name === 'README.md');
  assert.ok(readme, 'README.md should exist');
  assert.equal(readme.isDir, false);
});

test('buildFileTree: directories sort before files, then alphabetical', () => {
  const files = [
    { path: '/p/zebra.txt' },
    { path: '/p/api/handler.go' },
    { path: '/p/alpha.txt' },
    { path: '/p/db/store.go' },
  ];
  const tree = buildFileTree(files);
  // Dirs first: api, db, then files: alpha.txt, zebra.txt
  assert.equal(tree[0].name, 'api');
  assert.equal(tree[0].isDir, true);
  assert.equal(tree[1].name, 'db');
  assert.equal(tree[1].isDir, true);
  assert.equal(tree[2].name, 'alpha.txt');
  assert.equal(tree[3].name, 'zebra.txt');
});

test('buildFileTree: depth increases with nesting', () => {
  const files = [
    { path: '/project/a/b/c/deep.txt' },
    { path: '/project/top.txt' }, // ensures common prefix is /project/
  ];
  const tree = buildFileTree(files);
  const aDir = tree.find(n => n.name === 'a');
  assert.ok(aDir, 'a/ directory should exist');
  assert.equal(aDir.depth, 0); // a/
  assert.equal(aDir.children[0].depth, 1); // b/
  assert.equal(aDir.children[0].children[0].depth, 2); // c/
  assert.equal(aDir.children[0].children[0].children[0].depth, 3); // deep.txt
  assert.equal(aDir.children[0].children[0].children[0].name, 'deep.txt');
});

test('buildFileTree: directories with git changes are open by default', () => {
  const files = [
    { path: '/p/clean/file.go' },
    { path: '/p/dirty/changed.go', git_status: 'M' },
  ];
  const tree = buildFileTree(files);
  const clean = tree.find(n => n.name === 'clean');
  const dirty = tree.find(n => n.name === 'dirty');
  assert.equal(clean.open, false);
  assert.equal(dirty.open, true);
});

test('buildFileTree: backslash paths normalized', () => {
  const files = [
    { path: 'C:\\Users\\dev\\project\\main.go' },
    { path: 'C:\\Users\\dev\\project\\util.go' },
  ];
  const tree = buildFileTree(files);
  assert.equal(tree.length, 2);
  assert.ok(tree.some(n => n.name === 'main.go'));
  assert.ok(tree.some(n => n.name === 'util.go'));
});

// --- commonPrefix ------------------------------------------------------------

test('commonPrefix: empty array returns empty string', () => {
  assert.equal(commonPrefix([]), '');
});

test('commonPrefix: single path returns its directory', () => {
  assert.equal(commonPrefix(['/home/user/project/main.go']), '/home/user/project/');
});

test('commonPrefix: finds shared directory prefix', () => {
  assert.equal(
    commonPrefix(['/home/user/project/src/a.go', '/home/user/project/src/b.go']),
    '/home/user/project/src/'
  );
});

test('commonPrefix: different leaf directories', () => {
  assert.equal(
    commonPrefix(['/project/api/handler.go', '/project/db/store.go']),
    '/project/'
  );
});

test('commonPrefix: returns / when paths share only root', () => {
  assert.equal(
    commonPrefix(['/foo/a.txt', '/bar/b.txt']),
    '/'
  );
});

// --- filterFileTree ----------------------------------------------------------
// Filters a tree to only show nodes matching a text query. Matching directories
// stay open, and parent directories of matches are included.

test('filterFileTree: empty query returns tree unchanged', () => {
  const tree = buildFileTree([
    { path: '/p/main.go' },
    { path: '/p/util.go' },
  ]);
  const filtered = filterFileTree(tree, '');
  assert.equal(filtered.length, tree.length);
});

test('filterFileTree: null/undefined query returns tree unchanged', () => {
  const tree = buildFileTree([{ path: '/p/main.go' }]);
  assert.equal(filterFileTree(tree, null).length, 1);
  assert.equal(filterFileTree(tree, undefined).length, 1);
});

test('filterFileTree: filters files by name', () => {
  const tree = buildFileTree([
    { path: '/p/main.go' },
    { path: '/p/test.go' },
    { path: '/p/readme.md' },
  ]);
  const filtered = filterFileTree(tree, 'main');
  assert.equal(filtered.length, 1);
  assert.equal(filtered[0].name, 'main.go');
});

test('filterFileTree: case-insensitive match', () => {
  const tree = buildFileTree([
    { path: '/p/README.md' },
    { path: '/p/main.go' },
  ]);
  const filtered = filterFileTree(tree, 'readme');
  assert.equal(filtered.length, 1);
  assert.equal(filtered[0].name, 'README.md');
});

test('filterFileTree: includes parent directories of matching files', () => {
  const tree = buildFileTree([
    { path: '/p/src/main.go' },
    { path: '/p/src/util.go' },
    { path: '/p/docs/readme.md' },
  ]);
  const filtered = filterFileTree(tree, 'main');
  // Should include src/ directory containing main.go
  assert.equal(filtered.length, 1); // src dir
  assert.equal(filtered[0].name, 'src');
  assert.equal(filtered[0].isDir, true);
  assert.equal(filtered[0].open, true); // forced open to show match
  assert.equal(filtered[0].children.length, 1);
  assert.equal(filtered[0].children[0].name, 'main.go');
});

test('filterFileTree: no matches returns empty', () => {
  const tree = buildFileTree([
    { path: '/p/main.go' },
  ]);
  const filtered = filterFileTree(tree, 'nonexistent');
  assert.equal(filtered.length, 0);
});

// --- flattenVisibleNodes -----------------------------------------------------
// Flattens the tree into a list of nodes that are currently visible (i.e.,
// their parent directories are open). This is what gets rendered in the sidebar.

test('flattenVisibleNodes: empty tree returns empty array', () => {
  assert.deepEqual(flattenVisibleNodes([]), []);
});

test('flattenVisibleNodes: flat files all visible', () => {
  const tree = buildFileTree([
    { path: '/p/a.go' },
    { path: '/p/b.go' },
  ]);
  const visible = flattenVisibleNodes(tree);
  assert.equal(visible.length, 2);
  assert.equal(visible[0].name, 'a.go');
  assert.equal(visible[1].name, 'b.go');
});

test('flattenVisibleNodes: closed directory hides children', () => {
  const tree = buildFileTree([
    { path: '/p/src/main.go' },
    { path: '/p/src/util.go' },
    { path: '/p/readme.txt' },
  ]);
  // src/ exists because files span multiple directories under /p/
  const srcDir = tree.find(n => n.name === 'src');
  assert.ok(srcDir, 'src directory should exist');
  srcDir.open = false;
  const visible = flattenVisibleNodes(tree);
  // Should see: src/ (closed), readme.txt
  assert.equal(visible.length, 2);
  assert.equal(visible[0].name, 'src');
});

test('flattenVisibleNodes: open directory shows children', () => {
  const tree = buildFileTree([
    { path: '/p/src/main.go' },
    { path: '/p/src/util.go' },
    { path: '/p/readme.txt' },
  ]);
  const srcDir = tree.find(n => n.name === 'src');
  assert.ok(srcDir);
  srcDir.open = true;
  const visible = flattenVisibleNodes(tree);
  // Should see: src/, main.go, util.go, readme.txt
  assert.equal(visible.length, 4);
  assert.equal(visible[0].name, 'src');
  assert.equal(visible[1].name, 'main.go');
  assert.equal(visible[2].name, 'util.go');
  assert.equal(visible[3].name, 'readme.txt');
});

test('flattenVisibleNodes: toggling directory changes visibility', () => {
  const tree = buildFileTree([
    { path: '/p/src/main.go', git_status: 'M' },
    { path: '/p/tests/test.go' },
  ]);
  // src/ is open (has changes), tests/ is closed
  const visible1 = flattenVisibleNodes(tree);
  const srcDir = tree.find(n => n.name === 'src');
  assert.ok(srcDir.open);
  // Should see: src/, main.go, tests/
  assert.equal(visible1.length, 3);

  // Close src/
  srcDir.open = false;
  const visible2 = flattenVisibleNodes(tree);
  // Should see: src/, tests/
  assert.equal(visible2.length, 2);
});

// --- fileTypeFromPath --------------------------------------------------------
// Determines a file type category for display purposes (icons, syntax hints).

test('fileTypeFromPath: common extensions', () => {
  assert.equal(fileTypeFromPath('/foo/main.go'), 'go');
  assert.equal(fileTypeFromPath('/foo/app.js'), 'javascript');
  assert.equal(fileTypeFromPath('/foo/app.ts'), 'typescript');
  assert.equal(fileTypeFromPath('/foo/style.css'), 'css');
  assert.equal(fileTypeFromPath('/foo/page.html'), 'html');
  assert.equal(fileTypeFromPath('/foo/data.json'), 'json');
  assert.equal(fileTypeFromPath('/foo/notes.md'), 'markdown');
  assert.equal(fileTypeFromPath('/foo/app.py'), 'python');
  assert.equal(fileTypeFromPath('/foo/main.rs'), 'rust');
});

test('fileTypeFromPath: case-insensitive extension', () => {
  assert.equal(fileTypeFromPath('/foo/README.MD'), 'markdown');
  assert.equal(fileTypeFromPath('/foo/App.JS'), 'javascript');
});

test('fileTypeFromPath: unknown extension returns "text"', () => {
  assert.equal(fileTypeFromPath('/foo/data.xyz'), 'text');
});

test('fileTypeFromPath: no extension returns "text"', () => {
  assert.equal(fileTypeFromPath('/foo/Makefile'), 'text');
  assert.equal(fileTypeFromPath('Dockerfile'), 'text');
});

test('fileTypeFromPath: image extensions return "image"', () => {
  assert.equal(fileTypeFromPath('/foo/logo.png'), 'image');
  assert.equal(fileTypeFromPath('/foo/photo.jpg'), 'image');
  assert.equal(fileTypeFromPath('/foo/icon.svg'), 'image');
});

// --- navigation simulation ---------------------------------------------------
// Simulates the click-to-navigate behavior: clicking a directory toggles it,
// clicking a file selects it.

test('clicking a directory toggles its open state', () => {
  const tree = buildFileTree([
    { path: '/p/src/main.go' },
    { path: '/p/src/util.go' },
    { path: '/p/readme.txt' },
  ]);
  const srcDir = tree.find(n => n.name === 'src');
  assert.ok(srcDir);
  assert.equal(srcDir.isDir, true);
  assert.equal(srcDir.open, false);

  // Simulate click: toggle open
  srcDir.open = !srcDir.open;
  assert.equal(srcDir.open, true);

  // Children now visible: src/, main.go, util.go, readme.txt
  let visible = flattenVisibleNodes(tree);
  assert.equal(visible.length, 4);

  // Click again: toggle closed
  srcDir.open = !srcDir.open;
  assert.equal(srcDir.open, false);

  // Only src/ and readme.txt visible
  visible = flattenVisibleNodes(tree);
  assert.equal(visible.length, 2);
});

test('clicking into nested subdirectories works', () => {
  const tree = buildFileTree([
    { path: '/p/a/b/c/file.txt' },
    { path: '/p/top.txt' }, // ensures common prefix is /p/, creating directory structure
  ]);
  // All dirs closed by default: a/ and top.txt
  assert.equal(flattenVisibleNodes(tree).length, 2); // a/, top.txt

  // Open a/
  const aDir = tree.find(n => n.name === 'a');
  aDir.open = true;
  assert.equal(flattenVisibleNodes(tree).length, 3); // a/, b/, top.txt

  // Open b/
  aDir.children[0].open = true;
  assert.equal(flattenVisibleNodes(tree).length, 4); // a/, b/, c/, top.txt

  // Open c/
  aDir.children[0].children[0].open = true;
  assert.equal(flattenVisibleNodes(tree).length, 5); // a/, b/, c/, file.txt, top.txt
});

test('selecting a file returns its path for content loading', () => {
  const tree = buildFileTree([
    { path: '/project/src/main.go', action: 'edit', git_status: 'M' },
  ]);
  // Open the directory to reach the file
  tree[0].open = true;
  const visible = flattenVisibleNodes(tree);
  const fileNode = visible.find(n => !n.isDir);
  assert.ok(fileNode);
  assert.equal(fileNode.path, '/project/src/main.go');
  assert.equal(fileNode.isDir, false);
  // The path is what gets passed to the file content API
});
