import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dir = dirname(fileURLToPath(import.meta.url));
const html = readFileSync(join(dir, 'index.html'), 'utf8');
const css = readFileSync(join(dir, 'style.css'), 'utf8');

// Mobile skills tab lives between the "Skills Tab" and "Tasks Tab" comments.
const mobileSkills = html.slice(html.indexOf('<!-- Skills Tab -->'), html.indexOf('<!-- Tasks Tab -->'));

test('mobile skills tab has All/Global/Project filter pills', () => {
  assert.match(mobileSkills, /skillsFilter = 'all'/);
  assert.match(mobileSkills, /skillsFilter = 'global'/);
  assert.match(mobileSkills, /skillsFilter = 'project'/);
});

test('mobile skills tab renders the filtered list, not the raw list', () => {
  assert.match(mobileSkills, /x-for="skill in filteredSkills"/);
});

test('mobile skills tab tints project skills like desktop', () => {
  assert.match(mobileSkills, /skill\.dir === 'project'/);
});

test('mobile skills tab has a text filter input bound to skillsTextFilter', () => {
  assert.match(
    mobileSkills,
    /x-model="skillsTextFilter"/,
    'mobile Skills tab must contain an input with x-model="skillsTextFilter"'
  );
});

test('mobile skills tab text filter has a clear button', () => {
  assert.match(
    mobileSkills,
    /skillsTextFilter\s*=\s*''/,
    'mobile Skills tab must have a clear button that resets skillsTextFilter'
  );
});

test('mobile skills and issues lists are not height-clipped', () => {
  assert.match(css, /\.issue-list\.full\s*\{[^}]*max-height:\s*none/);
  assert.match(mobileSkills, /class="issue-list full"/);
  const mobileIssues = html.slice(html.indexOf('<!-- GitHub Issues (mobile) -->'), html.indexOf('<!-- Jira Placeholder (mobile) -->'));
  assert.match(mobileIssues, /class="issue-list full"/);
});

// Regression: existing mobile search inputs still present
test('mobile Issues tab still has search input (regression)', () => {
  const mobileOverlay = html.slice(html.indexOf('<!-- Mobile Menu Overlay -->'));
  const mobileIssues = mobileOverlay.slice(
    mobileOverlay.indexOf('<!-- Issues Tab -->'),
    mobileOverlay.indexOf('<!-- Pull Requests Tab -->')
  );
  assert.match(mobileIssues, /x-model="githubIssuesSearch"/, 'Issues search input must still exist');
});

test('mobile PRs tab still has search input (regression)', () => {
  const mobileOverlay = html.slice(html.indexOf('<!-- Mobile Menu Overlay -->'));
  const mobilePRs = mobileOverlay.slice(
    mobileOverlay.indexOf('<!-- Pull Requests Tab -->'),
    mobileOverlay.indexOf('<!-- Skills Tab -->')
  );
  assert.match(mobilePRs, /x-model="githubPullsSearch"/, 'PRs search input must still exist');
});

test('mobile Make tab still has filter input (regression)', () => {
  const mobileOverlay = html.slice(html.indexOf('<!-- Mobile Menu Overlay -->'));
  const mobileMake = mobileOverlay.slice(
    mobileOverlay.indexOf('<!-- Make Tab -->'),
    mobileOverlay.indexOf('<!-- Tasks Tab -->')
  );
  assert.match(mobileMake, /x-model="makeTargetsTextFilter"/, 'Make targets filter input must still exist');
});
