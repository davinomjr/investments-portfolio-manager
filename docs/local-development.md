# Local development

### Running the full stack locally

```bash
# Backend (Go) — listens on 127.0.0.1:8000
make run backend

# Frontend (Next.js) — listens on localhost:3000
make run frontend

# Worker (one-off commands)
cd worker
python -m venv .venv && source .venv/bin/activate
pip install -e .
IBKR_FLEX_TOKEN=... IBKR_FLEX_QUERY_ID=... python -m app.main import-ibkr --json
```

### Phone check with fake data

Runs the dashboard, the cash flow form and the Rules page on a phone against a local API with fake data. The password is `fake-local-password`; it works only for the fake database.

```bash
make cashflow-fake-db                       # once; writes database/cashflow-fake.db and .env; refuses to overwrite
# In a fresh terminal, so no real credentials are exported in the shell:
(set -a; . database/cashflow-fake.env || exit 1; set +a; : "${DATABASE_URL:?unset}"; : "${AUTH_JWT_SECRET:?unset}"; cd backend && go run ./cmd/api)   # API on 127.0.0.1:8000; refuses to start without both
# In another terminal: the variables set inline override frontend/.env.local, which points at the real API.
(cd frontend && INTERNAL_API_BASE_URL=http://127.0.0.1:8000 NEXT_PUBLIC_API_BASE_URL=/api NEXT_PUBLIC_BASE_PATH= npx next dev -H 0.0.0.0 -p 3000)   # dashboard on all interfaces, port 3000
ipconfig getifaddr en0                      # the Mac's LAN address
```

Fake data made before the 32-byte minimum for `AUTH_JWT_SECRET` has a short secret, and the API now refuses to start with it. Rebuild it: remove `database/cashflow-fake.db` and `database/cashflow-fake.env`, then run `make cashflow-fake-db` again.

The generated env file sets `AUTH_COOKIE_SECURE=false`, so the phone's session cookies work over plain HTTP. Fake data made before that setting existed lacks it, and the sign-in then fails on the phone; rebuild it the same way.

On the phone (same Wi-Fi): `http://<LAN address>:3000/login`, then `/cashflow` and `/cashflow/rules`. The API stays on localhost: the phone reaches it through the Next server's `/api` proxy, so no CORS or auth setting changes. Do not use `make run backend` for this, because it also sources `backend/.env`. Stop both servers with Ctrl-C. macOS may ask to allow incoming connections for the Node process.

### Setup from scratch

```bash
make setup-backend    # go mod tidy
make setup-frontend   # npm install (inside frontend/)
```

### Running tests

```bash
# Backend unit tests
make test

# Frontend unit tests (Vitest)
cd frontend && npm test

# There are no worker tests yet
```

### Building

There is no explicit build step for development. For production:
- Backend: `go build ./cmd/api` → produces a single binary
- Frontend: `npm run build` inside `frontend/`
