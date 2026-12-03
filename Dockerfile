# Stage 1: Build Go binary
FROM golang:1.25-alpine AS go-builder
WORKDIR /build
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
RUN CGO_ENABLED=0 go build -o /app/server ./cmd/api

# Stage 2: Runtime with Python (IBKR worker) + Go binary
FROM python:3.13-slim AS runtime

WORKDIR /app

# Install Python worker
COPY worker/ ./worker/
RUN pip install --no-cache-dir -e ./worker

# Copy Go binary
COPY --from=go-builder /app/server ./server

# Create runtime directories
RUN mkdir -p /data/cache

ENV DATABASE_URL=/data/portfolio.db
# On the /data volume so the Tesouro price index and CVM downloads survive
# deploys (otherwise bond quotes are stale for ~1 min after every deploy).
ENV DATA_CACHE_DIR=/data/cache
ENV WORKER_DIR=/app/worker
ENV WORKER_PYTHON=python3

EXPOSE 8000
CMD ["./server"]
