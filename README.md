# Portfolio Manager

Current structure:

- `frontend/`: Next.js dashboard for portfolio import, holdings review, and quarterly results
- `backend/`: primary Go API
- `backend-python/`: historical FastAPI backend kept for reference
- `worker/`: Python worker for the IBKR Flex Query import
- `database/`: database bootstrap artifacts
- `simulator/`: reserved for the upcoming scenario and Monte Carlo engine

## Current scope

Implemented now:

- Open Finance sync via Meu Pluggy: `POST /portfolio/import-pluggy` (Brazilian holdings)
- IBKR Flex Query sync: `POST /portfolio/import-ibkr`
- built-in daily sync scheduler (`SYNC_TIMES`, BRT)
- Portfolio read endpoints: `GET /portfolio`, `GET /positions`
- latest quarterly stock results endpoint: `GET /stocks/latest-results`
- Monte Carlo simulation endpoint: `GET /portfolio/monte-carlo`

Planned next:

- scenario engine tuning and richer portfolio analysis workflows

## Run the Go backend

```bash
cd /path/to/investments-portfolio-manager
make run backend
```

The API runs on `http://127.0.0.1:8000` by default.

## Run the frontend

```bash
cd /path/to/investments-portfolio-manager
make run frontend
```

The frontend uses a local `/api` proxy to the Go backend by default.

## IBKR worker

The Go backend runs the worker as a subprocess for IBKR syncs. To run it directly:

```bash
cd worker
python -m venv .venv
source .venv/bin/activate
pip install -e .
IBKR_FLEX_TOKEN=... IBKR_FLEX_QUERY_ID=... python -m app.main import-ibkr --json
```

Set `WORKER_PYTHON` if the backend should use a different Python executable.

## Quarterly Results Setup

The quarterly results panel now uses official CVM `ITR` quarterly filings.

Notes:

- no paid API key is required
- the backend downloads the latest `ITR` zip from CVM and caches it locally
- issuers are matched by CNPJ when one is stored, otherwise by the company name from the Pluggy sync

## Legacy Python backend

```bash
cd /path/to/investments-portfolio-manager
make run backend-python
```

This is kept only for reference and comparison. The main app should use the Go backend under `backend/`.
