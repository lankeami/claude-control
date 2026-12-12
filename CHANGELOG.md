

## 2026-12-12

- [cfd7140](https://github.com/lankeami/claude-control/commit/cfd7140ee7121aa45411679def76c82f4548509d) test: failing status-line model seeding test (issue #382, TDD red)
  Adds server/web/static/status-line-model.test.mjs, which extracts the real selectSession and startSessionSSE methods from app.js (pr-branch-switch eval pattern) and asserts:
