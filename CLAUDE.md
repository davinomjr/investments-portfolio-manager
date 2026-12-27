# CLAUDE.md — Investments Portfolio Manager

@AGENTS.md

This document provides guidance for AI assistants working in this repository. The git flow, PR rules and short list of rules live in `AGENTS.md` (imported above); this file keeps the detailed reference.

---

## Project Overview

A full-stack **Brazilian stock portfolio management application** that syncs holdings via Open Finance (Meu Pluggy) and IBKR Flex Query, shows allocation charts, runs Monte Carlo simulations, and shows FII metrics and cash flow.

**Tech stack:**

| Layer     | Technology                              |
|-----------|-----------------------------------------|
| Backend   | Go 1.24, pure-Go SQLite (`modernc.org/sqlite`) |
| Frontend  | Next.js 15, React 19, Tailwind CSS 3, TypeScript 5 |
| Worker    | Python (IBKR Flex Query import, stdlib only) |
| Database  | SQLite (WAL mode, single file `database/portfolio.db`) |
| CI/CD     | GitHub Actions (tests, build, issue summarization); Railway deploys `main` |

---

## Repository Layout

```
investments-portfolio-manager/
├── backend/                  # Go REST API
│   ├── cmd/api/main.go       # Entry point
│   └── internal/
│       ├── config/config.go  # Env-based config loading
│       ├── db/db.go          # SQLite open + schema migration
│       ├── httpapi/router.go # Route registration & JSON handlers
│       ├── models/models.go  # Shared response structs
│       └── services/
│           ├── service.go          # Core business logic
│           └── service_montecarlo_test.go
├── frontend/                 # Next.js dashboard
│   ├── app/
│   │   ├── layout.tsx        # Root layout + TopNav
│   │   ├── page.tsx          # Portfolio dashboard (SSR)
│   │   ├── fiis/page.tsx     # FII metrics view
│   │   ├── cashflow/page.tsx # Monthly cash flow review, search and per-row overrides
│   │   └── simulator/page.tsx
│   ├── components/           # All UI components
│   └── lib/
│       ├── api.ts            # Typed fetch wrappers for all API calls
│       └── asset-style.ts    # Asset-type colour/icon constants
├── worker/                   # Python IBKR worker (invoked by the backend)
│   └── app/
│       ├── main.py           # CLI entry point (import-ibkr)
│       ├── ibkr_extractor.py # IBKR Flex Web Service client
│       └── models.py         # Holding, ImportResult dataclasses
├── backend-python/           # Legacy Python backend (reference only — do not modify)
├── database/
│   └── init.sql              # Reference PostgreSQL DDL (schema is auto-migrated in Go)
├── simulator/                # Reserved — Monte Carlo engine (future)
├── Makefile                  # Developer convenience targets
└── README.md                 # User-facing project overview
```

---

## Development Workflows

See `docs/local-development.md`.

---

## Key Conventions

### Go (backend)

- **Package layout follows clean architecture**: config → db → models → services → httpapi. Layers only import downward.
- **All handlers live in `httpapi/router.go`**. A handler calls a `Service` method and writes JSON.
- **The `Service` struct** (in the `services` package) is the only layer that touches the database. SQL lives inside the `services` package (`service.go` and the feature files such as `history.go`, `quotes.go`, `pluggy_lots.go`) and `db.go`.
- **Error responses** always use `{"detail": "message"}` with an appropriate HTTP status code.
- **Async jobs**: POST endpoints that trigger long-running work return `202 Accepted` with a job ID immediately; clients poll `GET /portfolio/import-jobs/latest`.
- **CORS**: The CORS middleware (`router.go`) permits `http://localhost:3000` only. Update this if the frontend port changes.
- **Configuration via environment variables**: see `docs/configuration.md`.
- **SQLite only** (`modernc.org/sqlite` — pure Go, no CGO). Do not introduce CGO or Postgres dependencies without discussion.
- **Schema changes**: Add new `CREATE TABLE IF NOT EXISTS` or `ALTER TABLE` statements inside the migration function in `internal/db/db.go`. There is no external migration tool.
- **Test style**: Table-driven tests, mock HTTP servers via `net/http/httptest`. See `pluggy_test.go` for the established pattern.

### TypeScript / Next.js (frontend)

- **Data fetching is server-side** in `page.tsx` files using `async` components and `Promise.all()`.
- **Client components** (interactive UI) use `"use client"` and are placed in `components/`.
- **All API calls go through `lib/api.ts`**. Never call `fetch()` directly in a component; add a typed wrapper there instead.
- **Path alias**: `@/*` maps to the project root (configured in `tsconfig.json`).
- **Styling**: Tailwind utility classes with a custom palette — use the design tokens:
  - `ink` — primary dark background
  - `sand` — secondary/muted backgrounds
  - `clay` — accent / hover states
  - `pine` — success / positive
  - `gold` — warning / neutral highlight
  - Font: serif (Georgia) via Tailwind config
- **Dark theme throughout** — do not introduce light-mode-only colours.
- **No test suite exists yet** for the frontend. When adding tests, use Jest + React Testing Library (already installed as dev deps).
- **API proxy**: `next.config.ts` rewrites `/api/*` to the backend at `INTERNAL_API_BASE_URL`. Set `NEXT_PUBLIC_API_BASE_URL=/api` in `.env.local`.

### Python (worker)

- **Only job**: fetch IBKR positions from the Flex Web Service (plain HTTPS, no browser, no third-party dependencies).
- **Configuration via environment variables**: `IBKR_FLEX_TOKEN`, `IBKR_FLEX_QUERY_ID` (passed in by the backend).
- **CLI subcommand**: `import-ibkr`. Keep the CLI interface stable; the backend invokes the worker as a subprocess.
- **Output contract**: the worker writes JSON to stdout when called with `--json`. The Go backend reads this output — any change to the JSON schema must be reflected in `models.go`.

---

## Database Schema (SQLite)

See `docs/database.md`.

---

## API Endpoints (backend)

See `docs/api.md`.

---

## Important Files to Know

| File | Why it matters |
|------|---------------|
| `backend/internal/services/service.go` | Core logic for all features; start here for backend changes |
| `backend/internal/httpapi/router.go` | All HTTP routes and request/response wiring |
| `backend/internal/db/db.go` | Schema migrations; edit here to add tables/columns |
| `frontend/lib/api.ts` | Single source of truth for frontend↔backend API contract |
| `frontend/app/page.tsx` | Main dashboard — server-side data fetching entry point |
| `backend/internal/services/pluggy.go` | Open Finance sync and mapping of Pluggy investments to holdings |
| `Makefile` | Developer scripts — check here before writing new shell commands |

---

## What to Avoid

- **Do not modify `backend-python/`** — this is legacy reference code only.
- **Do not introduce CGO** in the Go backend; the SQLite driver is pure Go by design.
- **Do not hard-code localhost URLs** in source files; use environment variables or the Next.js proxy rewrite.
- **Do not commit secrets**: `.gitignore` excludes `.env`, `frontend/.env.local`, and the SQLite database. Never add these files to the repository.
- **Do not change the worker's stdout JSON schema** without updating `backend/internal/models/models.go` and the parsing code in `service.go`.
- **Do not add light-mode styles** without confirming the design direction — the UI is intentionally dark-themed.

---

## CI/CD

GitHub Actions workflows in `.github/workflows/`:
- `test.yml` (job `backend`): runs `make test` on pushes to `main` and on PRs.
- `go.yml` (job `build`): runs `go build ./...` and `go test ./...` in `backend/` on pushes to `main` and on PRs.
- `summary.yml`: auto-summarizes new issues using GitHub's AI inference action.

`backend` and `build` are required checks on `main`. CI does not run `go vet`. There is no deploy workflow: Railway deploys from `main` automatically.

---

## Branching, Commits & Pull Requests

See the "Git flow" section of `AGENTS.md`. PR descriptions follow `.github/pull_request_template.md` (`### What`, `### Why`, `### Testing`). PR titles start with an uppercase letter; commit messages stay imperative and lowercase.

---

## Production Deployment (Railway)

See `docs/deployment.md`.

### Debugging

Also see `~/.claude/projects/-Users-davinomjr-dev-investments-portfolio-manager/memory/feedback_dont_pivot_away.md`: once the user commits to a hard debugging path, stick with it — don't unsolicited-recommend pivoting to an easier alternative.
