# AGENTS.md

Brazilian stock portfolio manager (Pluggy Open Finance + IBKR): Go API (SQLite), Next.js dashboard, small Python worker for the IBKR import. Details and conventions: `CLAUDE.md`.

## Why main is special
- Railway deploys `main` automatically and there is no other deploy step, so a merge to `main` is a production deploy.
- `main` is protected: changes need a pull request with the `backend` and `build` checks passing.
- The repo only allows merge commits and deletes merged branches automatically.

## Git flow
1. Branch from an up-to-date `main` as `feature/<short-description>`.
2. Commits are imperative and lowercase (`add monte carlo endpoint`, `fix: sentiment ttl check`), one logical change each.
3. Before opening a PR, run `make test` and, in `backend/`, `go build ./...` and `go vet ./...`. CI runs the build and the tests but not `go vet`.
4. Run the `reviewer` subagent on the branch and put its findings, and what it did not check, in the PR's Testing section. If your tool has no `reviewer` agent, do a self-review and say so there.
5. Open the PR with a title that starts with an uppercase letter and a body from `gh pr create --body-file` (`gh --body` skips the template). Use the template's sections: `### What`, `### Why`, `### Testing`. Never leave the body empty or a bare commit list. Edit an existing PR with `gh pr edit --body-file`.
6. Agents open the PR. The owner merges.
7. Agents may push feature branches. Agents never push to `main`, never force-push, and never merge a PR.

## Rules and why
- SQLite only, pure Go driver, no CGO: the build stays a single binary. Don't add CGO or Postgres without asking.
- The worker's stdout JSON is a contract with `backend/internal/models/models.go` and the parsing in `service.go`. Change them together.
- The UI is dark on purpose. Don't add light-mode styles without asking.
- Don't open or print `.env` files. Running the Makefile targets that load them is fine.
- Don't call production (`davinomjr.com/investments` and the Railway services).

## Checks
- `make test` runs the backend unit tests. There are no frontend or worker tests yet.
