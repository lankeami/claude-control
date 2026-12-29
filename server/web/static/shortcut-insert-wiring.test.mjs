import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const html = readFileSync(join(dir, 'index.html'), 'utf8');
const css = readFileSync(join(dir, 'style.css'), 'utf8');
const app = readFileSync(join(dir, 'app.js'), 'utf8');

const sendShortcutBody = app.slice(app.indexOf('sendShortcut(value, mode) {'), app.indexOf('shortcutReorder(fromIdx, toIdx) {'));

test('index.html loads the shortcut-insert helper module', () => {
  assert.match(html, /<script type="module" src="\/shortcut-insert\.js"><\/script>/);
});

test('settings shortcut mode dropdown offers Insert', () => {
  assert.match(html, /<option value="insert">Insert ✎<\/option>/);
});

test('picker tiles get an insert modifier class and ✎ title', () => {
  assert.match(html, /'shortcut-picker-item--insert': sc\.mode === 'insert'/);
  assert.match(html, /sc\.mode === 'insert' \? '✎ ' \+ sc\.value/);
});

test('insert tiles have a blue outline and a stronger blue hover', () => {
  assert.match(css, /\.shortcut-picker-item--insert\s*\{[^}]*border:[^;]*rgba\(59,\s*130,\s*246,\s*0\.8\)/);
  assert.match(css, /\.shortcut-picker-item--insert:hover\s*\{[^}]*background:\s*var\(--active-fill-hover\)/);
});

test('sendShortcut handles insert mode before closing the picker', () => {
  const insertIdx = sendShortcutBody.indexOf("mode === 'insert'");
  const closeIdx = sendShortcutBody.indexOf('this.showShortcutPicker = false');
  assert.ok(insertIdx !== -1, 'insert branch missing');
  assert.ok(closeIdx !== -1, 'close missing');
  assert.ok(insertIdx < closeIdx, 'insert branch must return before the picker closes');
  assert.match(sendShortcutBody, /insertShortcut\(value\)/);
});

test('insertShortcut uses the helper and does not force focus', () => {
  const start = app.indexOf('insertShortcut(value) {');
  assert.ok(start !== -1, 'insertShortcut missing');
  const body = app.slice(start, app.indexOf('sendShortcut(value, mode) {'));
  assert.match(body, /_ccInsertAtCaret/);
  assert.doesNotMatch(body, /\.focus\(/);
  assert.match(body, /dispatchEvent\(new Event\('input'/);
});

test('textarea remembers its caret on blur', () => {
  const ta = html.slice(html.indexOf('<textarea x-ref="promptInput"'), html.indexOf('</textarea>', html.indexOf('<textarea x-ref="promptInput"')));
  assert.match(ta, /@blur="[^"]*promptCaret = \{ pos: \$el\.selectionStart, text: \$el\.value \}/);
});

test('insertShortcut ignores a stale caret snapshot', () => {
  const start = app.indexOf('insertShortcut(value) {');
  const body = app.slice(start, app.indexOf('sendShortcut(value, mode) {'));
  assert.match(body, /_ccRememberedCaret\(this\.promptCaret, this\.inputText\)/);
  assert.match(body, /this\.promptCaret = [^;]*\{ pos: res\.caret, text: res\.text \}/);
});
