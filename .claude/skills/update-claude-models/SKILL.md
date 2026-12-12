---
name: update-claude-models
description: Use when Claude model IDs or prices in this app are stale, a new Claude model ships, model names in the UI look outdated, or the user says "update models", "refresh models", or "pull latest models". Updating the Claude Code CLI does NOT update these — they are hardcoded in this repo.
---

# Update Claude Models

Fetch the current Claude model lineup and pricing from Anthropic's live docs, then apply them to every place this app hardcodes them.

**Why this exists:** the app pins model IDs and prices in source. `claude update` upgrades the CLI but never touches these files, so the app silently falls behind (e.g. it shipped pinned to Opus 4.6 long after Opus 5.5 existed).

## Step 1 — Fetch the live model list and pricing

No API key needed. The docs redirect, so `-L` is required — without it you get an empty 307 body.

```bash
curl -sL 'https://platform.claude.com/docs/en/about-claude/models/overview.md' -o /tmp/models-overview.md
curl -sL 'https://platform.claude.com/docs/en/about-claude/pricing.md' -o /tmp/claude-pricing.md

# Candidate model IDs:
grep -oE 'claude-(opus|sonnet|haiku|fable)-[0-9][0-9-]*' /tmp/models-overview.md | sort -u

# Base input/output $/MTok per model (first table in the pricing doc):
grep -E '^\| Claude (Opus|Sonnet|Haiku|Fable)' /tmp/claude-pricing.md
```

If both fetches fail, use the `claude-api` skill's cached model table as fallback and note in the PR that prices came from a cache, with its date.

## Step 2 — Map models to the app's four tiers

The app exposes exactly four tiers. Pick the **newest** model in each family:

| Tier | Pick | Role in app |
|---|---|---|
| Haiku | latest `claude-haiku-*` | default model (cost floor) |
| Sonnet | latest `claude-sonnet-*` | auto-escalation target (long messages / images) |
| Opus | latest `claude-opus-*` | user-selectable heavyweight |
| Fable | latest `claude-fable-*` | user-selectable frontier |

Rules:
- Use bare IDs exactly as the docs print them (`claude-opus-5-5`). Never invent date suffixes.
- Skip Mythos models (restricted availability) and anything marked retired/deprecated.
- Do not append `[1m]` to Fable — 1M context is the default on Fable 5.2+. (The suffix was a historical Claude Code hack for Fable 5.)
- For Haiku's tiered pricing (cheaper ≤100K-token prompts), use the **base ≤100K rate** and keep a comment noting the caveat — `calcCost` is a flat estimate by design.

## Step 3 — Apply to every hardcoded location

The inventory (verify it's still complete with the grep below):

1. **`server/api/pricing.go`** — the source of truth:
   - `ModelHaiku` / `ModelSonnet` / `ModelOpus` / `ModelFable` constants
   - `modelPrices` map (base input/output $/MTok)
   - Update the source-date comment above `modelPrices`
2. **`server/web/static/index.html`** — TWO model `<select>` dropdowns with literal `<option value="claude-...">` IDs (search `option value="claude-`), plus display copy mentioning model versions (e.g. "Haiku 4.5 is the default", "e.g., Opus 4.6")
3. **`server/api/pricing_test.go`** — `TestCalcCost_*` tests hardcode expected dollar amounts; recompute them from the new prices
4. Other tests reference the constants and literal old IDs as opaque strings (pass-through/override values) — those compile and pass unchanged; only update them if they assert on price math

Catch anything new (run from repo root; ignore `.claude-worktrees/` and `.claude/worktrees/` copies):

```bash
grep -rn --include='*.go' --include='*.html' --include='*.js' --include='*.swift' \
  -E 'claude-(opus|sonnet|haiku|fable)' server ios | grep -v worktrees
```

If a hit is in a file this skill doesn't list, update the file AND add it to the inventory above.

## Step 4 — Verify

```bash
cd server && go build -o /dev/null . && go test ./... -v
```

All tests must pass. If `TestCalcCost_*` fails, you forgot Step 3.3.

## Step 5 — Ship

Per repo workflow: feature branch (never main), push, open a **draft PR**. In the PR body include the old→new model mapping and the new prices with the fetch date.

## Common mistakes

- **Forgetting `-L` on curl** → empty file, grep finds nothing, agent concludes "docs unavailable". The 307 body is just the redirect path.
- **Updating pricing.go but only one of the two dropdowns in index.html** — there are two.
- **Editing files under `.claude-worktrees/` or `.claude/worktrees/`** — those are stale worktree copies; only the main tree counts.
- **Copying a price from the wrong pricing-table column** — the first table's columns are input / cache-write variants / cache-read / output. The app wants column 1 (input) and the last (output).
