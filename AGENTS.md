# AGENTS.md

Brazilian portfolio manager: Go API (SQLite), Next.js dashboard, small Python worker for the IBKR import. Details and conventions: `CLAUDE.md`.

## Why main is special
- Railway deploys `main` automatically and there is no other deploy step, so a merge to `main` is a production deploy.
- `main` is protected: changes need a pull request with the `backend` and `build` checks passing.

## Git flow
1. Branch from an up-to-date `main` as `feature/<short-description>`.
2. Commits are imperative and lowercase (`add monte carlo endpoint`, `fix: sentiment ttl check`), one logical change each.
3. Before opening a PR, run in `backend/`: `go vet ./...` and `go test ./...` (CI runs the same, plus `go build ./...`).
4. Run the `reviewer` subagent on the branch. Put its findings, and what it did not check, in the PR's Testing section.
5. Open the PR with a title that starts with an uppercase letter and a body from `gh pr create --body-file` (`gh --body` skips the template). Use the template's sections: `### What`, `### Why`, `### Testing`.
6. The owner merges, with a merge commit. The branch is deleted after the merge.
7. Agents may push feature branches. Agents never push to `main`, never force-push, and never merge a PR.

## Rules and why
- SQLite only, pure Go driver, no CGO: the build stays a single binary. Don't add CGO or Postgres without asking.
- The worker's stdout JSON is a contract with `backend/internal/models/models.go`. Change both together.
- The UI is dark on purpose. Don't add light-mode styles without asking.
- Never read or commit `.env` files, and never call production endpoints.

## Checks
- `make test` runs the backend unit tests. There are no frontend or worker tests yet.
