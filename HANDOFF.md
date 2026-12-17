# Handoff

### Done
- **#87 (merged):** added `.github/pull_request_template.md` (`### What` / `### Why` / `### Testing`) and documented the PR description style in `CLAUDE.md`. Agents creating PRs with `gh` must pass `--body-file` in that style, because `--body` bypasses the template.
- **#89 (this PR, open):** adds `.github/workflows/pr-title.yml`, which uppercases the first letter of a PR title on open/edit/reopen. Also documents the uppercase-title rule and corrects the CI/CD section of `CLAUDE.md` (`test.yml` and `go.yml` already build and test).
- **Branch `feature/test-yahoo-symbol-candidates`:** table-driven `TestYahooSymbolCandidates` (12 cases) in `backend/internal/services/quotes_test.go`, test-only. Reviewed, and review fixes applied (overrides map swapped via `t.Cleanup`, self-override case, EUR and lowercase `brl` cases). `go vet` and `go test ./internal/services/...` passed.

### Pending
- Merge #89 (not run in CI yet; verify by opening a PR with a lowercase title).
- **#88 is closed on purpose**, so the test PR can be reopened from the web form and the template checked. Open it from the `feature/test-yahoo-symbol-candidates` branch with a capitalized title.

### Notes
- The `brl` test case pins current behaviour: a lowercase currency gets no `.SA` suffix, while `fetchYahooQuote` compares currency case-insensitively. Decide whether that should be fixed in the function.
- `CLAUDE.md` is read by Claude Code only; an `AGENTS.md` with the same PR rules would cover other agents (not added).
