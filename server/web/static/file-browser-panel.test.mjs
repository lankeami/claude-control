import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  formatFileSize,
  formatModifiedTime,
  buildBreadcrumbs,
  languageFromPath,
  fileIcon,
} from './file-browser-panel.js';

// --- formatFileSize ----------------------------------------------------------
// Formats byte counts to human-readable strings like "1.5 KB", "3 MB", etc.

test('formatFileSize: zero bytes', () => {
  assert.equal(formatFileSize(0), '0 B');
});

test('formatFileSize: small bytes', () => {
  assert.equal(formatFileSize(100), '100 B');
  assert.equal(formatFileSize(1023), '1023 B');
});

test('formatFileSize: kilobytes', () => {
  assert.equal(formatFileSize(1024), '1 KB');
  assert.equal(formatFileSize(1536), '1.5 KB');
  assert.equal(formatFileSize(10240), '10 KB');
});

test('formatFileSize: megabytes', () => {
  assert.equal(formatFileSize(1048576), '1 MB');
  assert.equal(formatFileSize(5242880), '5 MB');
});

test('formatFileSize: gigabytes', () => {
  assert.equal(formatFileSize(1073741824), '1 GB');
});

test('formatFileSize: null/negative returns dash', () => {
  assert.equal(formatFileSize(null), '\u2014');
  assert.equal(formatFileSize(undefined), '\u2014');
  assert.equal(formatFileSize(-1), '\u2014');
});

// --- formatModifiedTime ------------------------------------------------------
// Formats RFC3339 timestamps to relative strings or short dates.

test('formatModifiedTime: null/empty returns dash', () => {
  assert.equal(formatModifiedTime(null), '\u2014');
  assert.equal(formatModifiedTime(''), '\u2014');
  assert.equal(formatModifiedTime(undefined), '\u2014');
});

test('formatModifiedTime: invalid date returns dash', () => {
  assert.equal(formatModifiedTime('not-a-date'), '\u2014');
});

test('formatModifiedTime: recent time shows "just now"', () => {
  const now = new Date().toISOString();
  assert.equal(formatModifiedTime(now), 'just now');
});

test('formatModifiedTime: minutes ago', () => {
  const fiveMinAgo = new Date(Date.now() - 5 * 60 * 1000).toISOString();
  assert.equal(formatModifiedTime(fiveMinAgo), '5m ago');
});

test('formatModifiedTime: hours ago', () => {
  const threeHoursAgo = new Date(Date.now() - 3 * 3600 * 1000).toISOString();
  assert.equal(formatModifiedTime(threeHoursAgo), '3h ago');
});

test('formatModifiedTime: old date shows short date', () => {
  const result = formatModifiedTime('2024-01-15T10:30:00Z');
  // Should contain "Jan" and "2024"
  assert.ok(result.includes('Jan'), 'should include month name');
  assert.ok(result.includes('2024'), 'should include year');
});

// --- buildBreadcrumbs --------------------------------------------------------
// Splits an absolute path into navigable breadcrumb segments.

test('buildBreadcrumbs: empty input returns empty', () => {
  assert.deepEqual(buildBreadcrumbs(''), []);
  assert.deepEqual(buildBreadcrumbs(null), []);
  assert.deepEqual(buildBreadcrumbs(undefined), []);
});

test('buildBreadcrumbs: root path', () => {
  const crumbs = buildBreadcrumbs('/');
  assert.equal(crumbs.length, 1);
  assert.equal(crumbs[0].label, '/');
  assert.equal(crumbs[0].path, '/');
});

test('buildBreadcrumbs: simple path', () => {
  const crumbs = buildBreadcrumbs('/Users/jay');
  assert.equal(crumbs.length, 3);
  assert.deepEqual(crumbs[0], { label: '/', path: '/' });
  assert.deepEqual(crumbs[1], { label: 'Users', path: '/Users' });
  assert.deepEqual(crumbs[2], { label: 'jay', path: '/Users/jay' });
});

test('buildBreadcrumbs: deep path', () => {
  const crumbs = buildBreadcrumbs('/home/user/projects/myapp/src');
  assert.equal(crumbs.length, 6);
  assert.equal(crumbs[0].label, '/');
  assert.equal(crumbs[5].label, 'src');
  assert.equal(crumbs[5].path, '/home/user/projects/myapp/src');
});

test('buildBreadcrumbs: backslash paths normalized', () => {
  const crumbs = buildBreadcrumbs('C:\\Users\\dev\\project');
  assert.ok(crumbs.length >= 3, 'should have multiple segments');
  // The first segment after root depends on how C: is handled
  // Just verify they all have label and path
  for (const c of crumbs) {
    assert.ok(c.label, 'each crumb should have a label');
    assert.ok(c.path, 'each crumb should have a path');
  }
});

// --- languageFromPath --------------------------------------------------------
// Maps file extensions to highlight.js language identifiers.

test('languageFromPath: common extensions', () => {
  assert.equal(languageFromPath('/foo/main.go'), 'go');
  assert.equal(languageFromPath('/foo/app.js'), 'javascript');
  assert.equal(languageFromPath('/foo/app.ts'), 'typescript');
  assert.equal(languageFromPath('/foo/style.css'), 'css');
  assert.equal(languageFromPath('/foo/page.html'), 'xml');
  assert.equal(languageFromPath('/foo/data.json'), 'json');
  assert.equal(languageFromPath('/foo/notes.md'), 'markdown');
  assert.equal(languageFromPath('/foo/app.py'), 'python');
  assert.equal(languageFromPath('/foo/main.rs'), 'rust');
  assert.equal(languageFromPath('/foo/main.rb'), 'ruby');
  assert.equal(languageFromPath('/foo/query.sql'), 'sql');
  assert.equal(languageFromPath('/foo/deploy.sh'), 'bash');
});

test('languageFromPath: unknown extension returns empty', () => {
  assert.equal(languageFromPath('/foo/data.xyz'), '');
});

test('languageFromPath: no extension returns empty', () => {
  assert.equal(languageFromPath('/foo/Makefile'), '');
  assert.equal(languageFromPath('Dockerfile'), '');
});

test('languageFromPath: null/empty returns empty', () => {
  assert.equal(languageFromPath(null), '');
  assert.equal(languageFromPath(''), '');
});

test('languageFromPath: case insensitive', () => {
  assert.equal(languageFromPath('/foo/App.JS'), 'javascript');
  assert.equal(languageFromPath('/foo/Style.CSS'), 'css');
});

// --- fileIcon ----------------------------------------------------------------
// Returns an icon character for directory or file entries.

test('fileIcon: directory entry', () => {
  const icon = fileIcon({ name: 'src', is_dir: true });
  assert.ok(icon.length > 0, 'should return a non-empty icon');
});

test('fileIcon: file entry', () => {
  const icon = fileIcon({ name: 'main.go', is_dir: false });
  assert.ok(icon.length > 0, 'should return a non-empty icon');
});

test('fileIcon: directory and file icons differ', () => {
  const dirIcon = fileIcon({ name: 'src', is_dir: true });
  const fileIconVal = fileIcon({ name: 'main.go', is_dir: false });
  assert.notEqual(dirIcon, fileIconVal, 'directory and file should have different icons');
});

test('fileIcon: null returns empty', () => {
  assert.equal(fileIcon(null), '');
  assert.equal(fileIcon(undefined), '');
});

// --- integration: breadcrumb navigation simulation ---------------------------
// Simulates the click-to-navigate behavior with breadcrumbs.

test('clicking a breadcrumb navigates to that path', () => {
  const crumbs = buildBreadcrumbs('/Users/jay/projects/myapp');
  // Click on "projects" breadcrumb
  const projectsCrumb = crumbs.find(c => c.label === 'projects');
  assert.ok(projectsCrumb, 'should find projects breadcrumb');
  assert.equal(projectsCrumb.path, '/Users/jay/projects');
  // The path from the breadcrumb would be used to fetch /api/filebrowser?path=...
});

test('breadcrumbs support navigating back to root', () => {
  const crumbs = buildBreadcrumbs('/very/deep/nested/path');
  const rootCrumb = crumbs[0];
  assert.equal(rootCrumb.label, '/');
  assert.equal(rootCrumb.path, '/');
});

// --- integration: entry classification simulation ----------------------------
// Verifies that the functions work together for a typical directory listing.

test('complete entry rendering: directory with size and time', () => {
  const entry = {
    name: 'src',
    path: '/home/user/project/src',
    is_dir: true,
    size: 4096,
    modified: new Date().toISOString(),
  };
  const icon = fileIcon(entry);
  const size = formatFileSize(entry.size);
  const time = formatModifiedTime(entry.modified);
  const lang = languageFromPath(entry.path);

  assert.ok(icon, 'should have an icon');
  assert.ok(size, 'should have formatted size');
  assert.equal(time, 'just now');
  assert.equal(lang, '', 'directory has no language');
});

test('complete entry rendering: source file', () => {
  const entry = {
    name: 'main.go',
    path: '/home/user/project/main.go',
    is_dir: false,
    size: 2048,
    modified: '2024-06-15T14:30:00Z',
  };
  const icon = fileIcon(entry);
  const size = formatFileSize(entry.size);
  const time = formatModifiedTime(entry.modified);
  const lang = languageFromPath(entry.path);

  assert.ok(icon, 'should have an icon');
  assert.equal(size, '2 KB');
  assert.ok(time.includes('2024'), 'should show date with year');
  assert.equal(lang, 'go');
});
