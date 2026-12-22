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
4. Run the `reviewer` subagent on the branch and fix its blocking findings. Keep its full output in the session's progress notes, not in the PR. The PR's Testing section says what passed and what was not checked. If your tool has no `reviewer` agent, do a self-review and say so there.
5. Open the PR with a title that starts with an uppercase letter and a body from `gh pr create --body-file` (`gh --body` skips the template). Use the template's sections: `### What`, `### Why`, `### Testing`. Never leave the body empty or a bare commit list. Edit an existing PR with `gh pr edit --body-file`.
6. Agents open the PR. The owner merges. The one exception is merging a stack when the owner asks for it in the session (see Stacked PRs).
7. Agents may push feature branches. Agents never push to `main`, never run `git push --force` or `-f`, and never merge a PR outside that exception. Restacking and pushing a stack's branches goes only through `gh stack`, which pushes with `--force-with-lease` (see Stacked PRs).

## Stacked PRs
- Multi-PR work is a native GitHub stack: the `gh stack` extension (`github/gh-stack`, public preview). Build and publish it with `gh stack add` and `gh stack submit --auto`; after a change to a lower PR, restack with `gh stack sync`. A stack needs a linear history, and hand-run rebases and base changes are how stacks get broken.
- Closing, changing the base of or deleting the branch of a stacked PR, and `gh stack unstack`, `link` and `modify`, are the owner's only. Merging a mid-stack PR also merges every PR below it, and closing one blocks every PR above it. Agents write a proposal and wait.
- Merging a stack is the owner's too, with one exception: the agent the owner is talking to (never a subagent) may merge after the owner's own message in the current conversation says "merge the stack". That covers one merge.
  - The agent names the leaf PR, checks out the leaf branch by name, and shows the PRs `gh stack view` lists. It stops if they differ from what the owner saw. It then runs `gh stack merge --merge` with no number, because a bare number can be read as a stack number. Never `--yes`.
  - `gh` does not prompt in a non-interactive shell, so the only gate is the tool's per-command permission prompt for `gh stack merge`. If there is none, or it is auto-approved, the agent asks in chat and waits. Never choose "allow always".
  - If the merge fails, is queued, or anything looks wrong, the agent stops and reports the exact error, `gh stack view` and `gh pr list`. It does not retry, restack, retarget, close, unstack or work around it.
- Load the `stacked-prs` and `stack-guard` skills before touching a stack.

## PR descriptions
- The reviewer reads the diff, so the body does not retell it. `### What`: one to three lines of intent, no lists of functions or files. `### Why`: one to three lines. `### Testing`: the commands that passed and what was not checked, nothing about who wrote or reviewed the tests.
- Caps: What 60, Why 60, Testing 80 words. `scripts/check-pr-body.sh <file>` (from the `stacked-prs` skill) must exit 0 before `gh pr create` or `gh pr edit`.
- A spec deviation appears only in the PR whose diff introduces it, in one line with no justification. Stack-wide decisions live once, in the ticket or design doc.
- No stack tables, subagent names or mutation lists in a PR body.

## Comments
- A comment says what the code cannot: why, a constraint, a trap. Never restate the code. A doc comment is one to three lines, and no comment block is over six lines. Longer explanations go in the PR description.
- Code and comments never refer to a ticket, issue, PR, test number, plan, spec or design doc ("PR 13", "Test 11", "ABC-123", "see plan"). This is a blocker in review, with no exceptions. The code must make sense without them.
- Before opening a PR, `scripts/check-comments.sh <parent>` (from the `stacked-prs` skill) must exit 0.

## Rules and why
- SQLite only, pure Go driver, no CGO: the build stays a single binary. Don't add CGO or Postgres without asking.
- The worker's stdout JSON is a contract with `backend/internal/models/models.go` and the parsing in `service.go`. Change them together.
- The UI is dark on purpose. Don't add light-mode styles without asking.
- Don't open or print `.env` files. Running the Makefile targets that load them is fine.
- Don't call production (`davinomjr.com/investments` and the Railway services). The one exception is read-only database queries through the owner's `prod-query.sh`, only when the owner asks for them in the session and approves each run. Query counts, ids and dates, never descriptions, amounts or other document or account data. Never write, trigger a sync or touch variables.

## Checks
- `make test` runs the backend unit tests. In `frontend/`, `npm test` runs the unit tests of the pure helpers in `lib/`, `npx tsc --noEmit` type-checks the test files too, and `npm run build` type-checks the app; CI runs `npm test` and `npx tsc --noEmit` in the `frontend` job. There are no worker tests yet.
