SHELL := $(shell which zsh 2>/dev/null || which bash)

PROJECT_ROOT := $(realpath $(dir $(lastword $(MAKEFILE_LIST))))
BACKEND_DIR := $(PROJECT_ROOT)/backend
BACKEND_PYTHON_DIR := $(PROJECT_ROOT)/backend-python
FRONTEND_DIR := $(PROJECT_ROOT)/frontend
FRONTEND_ENV_FILE := $(FRONTEND_DIR)/.env.local
GO_CACHE_DIR := $(PROJECT_ROOT)/.cache/go-build
GO_MOD_CACHE_DIR := $(PROJECT_ROOT)/.cache/go-mod
BACKEND_PYTHON_VENV := $(BACKEND_PYTHON_DIR)/.venv
BACKEND_PYTHON_BIN := $(BACKEND_PYTHON_VENV)/bin/python
BACKEND_PYTHON_PIP := $(BACKEND_PYTHON_VENV)/bin/pip

ifneq (,$(filter run,$(MAKECMDGOALS)))
RUN_TARGET := $(word 2,$(MAKECMDGOALS))
endif

FAKE_CASHFLOW_DB := $(PROJECT_ROOT)/database/cashflow-fake.db
FAKE_CASHFLOW_ENV := $(PROJECT_ROOT)/database/cashflow-fake.env
# Login password for the fake database is fake-local-password. The hash is for that fake database only.
FAKE_CASHFLOW_PASSWORD_HASH := $$2a$$12$$6OKyL8y81ofQo0L.tfRPduFwuMfG30/9fFwCe9uHnAiJIHfnhgUb6

.PHONY: help run backend backend-python frontend run-backend run-backend-python run-frontend setup-backend setup-backend-python setup-frontend test cashflow-fake-db

help:
	@echo "Usage:"
	@echo "  make run backend"
	@echo "  make run backend-python"
	@echo "  make run frontend"
	@echo "  make setup-backend"
	@echo "  make setup-backend-python"
	@echo "  make setup-frontend"
	@echo "  make test"
	@echo "  make cashflow-fake-db   (fake cash flow data for a local phone check; see docs/local-development.md)"

test:
	@cd "$(BACKEND_DIR)" && GOCACHE="$(GO_CACHE_DIR)" GOMODCACHE="$(GO_MOD_CACHE_DIR)" go test ./internal/...

# Builds fake cash flow data and the env file that points the API at it. Refuses to overwrite the database.
# The env file appears only when the generator succeeded and its output names both DATABASE_URL and a
# non-empty AUTH_JWT_SECRET. Without those the API would fall back to the real database, and it refuses a secret shorter than 32 bytes.
cashflow-fake-db:
	@if [ -e "$(FAKE_CASHFLOW_DB)" ]; then echo "remove $(FAKE_CASHFLOW_DB) first to rebuild the fake data"; exit 1; fi
	@mkdir -p "$(GO_CACHE_DIR)" "$(GO_MOD_CACHE_DIR)"
	@set -e; \
	raw=$$(mktemp "$(PROJECT_ROOT)/database/.cashflow-fake-out.XXXXXX"); \
	env=$$(mktemp "$(PROJECT_ROOT)/database/.cashflow-fake-env.XXXXXX"); \
	trap 'rm -f "$$raw" "$$env"' EXIT; \
	if ! (cd "$(BACKEND_DIR)" && GOCACHE="$(GO_CACHE_DIR)" GOMODCACHE="$(GO_MOD_CACHE_DIR)" go run ./cmd/cashflowfake -db "$(FAKE_CASHFLOW_DB)" -scenario rules > "$$raw"); then \
		echo "cashflow fake generator failed; $(FAKE_CASHFLOW_ENV) was not written"; exit 1; \
	fi; \
	sed -n -E "s/^([A-Z_]+)=(.*)$$/\1='\2'/p" "$$raw" > "$$env"; \
	printf "AUTH_PASSWORD='%s'\n" '$(FAKE_CASHFLOW_PASSWORD_HASH)' >> "$$env"; \
	if ! grep -Eq "^DATABASE_URL='.+'$$" "$$env" || ! grep -Eq "^AUTH_JWT_SECRET='.+'$$" "$$env"; then \
		echo "generator output lacks DATABASE_URL or a non-empty AUTH_JWT_SECRET; $(FAKE_CASHFLOW_ENV) was not written"; exit 1; \
	fi; \
	mv "$$env" "$(FAKE_CASHFLOW_ENV)"; \
	echo "wrote $(FAKE_CASHFLOW_DB) and $(FAKE_CASHFLOW_ENV)"

run:
ifeq ($(RUN_TARGET),backend)
	@$(MAKE) run-backend
else ifeq ($(RUN_TARGET),frontend)
	@$(MAKE) run-frontend
else ifeq ($(RUN_TARGET),backend-python)
	@$(MAKE) run-backend-python
else
	@echo "Usage: make run backend | make run backend-python | make run frontend"
	@exit 1
endif

setup-backend:
	@mkdir -p "$(GO_CACHE_DIR)" "$(GO_MOD_CACHE_DIR)"
	@cd "$(BACKEND_DIR)" && GOCACHE="$(GO_CACHE_DIR)" GOMODCACHE="$(GO_MOD_CACHE_DIR)" go mod tidy

backend:
	@:

run-backend: setup-backend
	@mkdir -p "$(GO_CACHE_DIR)" "$(GO_MOD_CACHE_DIR)"
	@cd "$(BACKEND_DIR)" && if [ -f .env ]; then set -a; source .env; set +a; fi && GOCACHE="$(GO_CACHE_DIR)" GOMODCACHE="$(GO_MOD_CACHE_DIR)" go run ./cmd/api

setup-backend-python:
	@if [ ! -d "$(BACKEND_PYTHON_VENV)" ]; then python3 -m venv "$(BACKEND_PYTHON_VENV)"; fi
	@cd "$(BACKEND_PYTHON_DIR)" && source "$(BACKEND_PYTHON_VENV)/bin/activate" && "$(BACKEND_PYTHON_PIP)" install --upgrade pip setuptools wheel
	@cd "$(BACKEND_PYTHON_DIR)" && source "$(BACKEND_PYTHON_VENV)/bin/activate" && "$(BACKEND_PYTHON_PIP)" install .

backend-python:
	@:

run-backend-python: setup-backend-python
	@cd "$(BACKEND_PYTHON_DIR)" && source "$(BACKEND_PYTHON_VENV)/bin/activate" && uvicorn app.main:app --reload

setup-frontend:
	@cd "$(FRONTEND_DIR)" && npm install

frontend:
	@:

run-frontend:
	@printf "NEXT_PUBLIC_API_BASE_URL=/api\nINTERNAL_API_BASE_URL=http://127.0.0.1:8000\nAPI_PROXY_TARGET=http://127.0.0.1:8000\n" > "$(FRONTEND_ENV_FILE)"
	@cd "$(FRONTEND_DIR)" && npm run dev
