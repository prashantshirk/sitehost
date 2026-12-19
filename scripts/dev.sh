#!/usr/bin/env bash
# SiteHost local dev: publisher :8090 + API :8080 + dashboard :5173
set -euo pipefail
cd "$(dirname "$0")/.."
export PLATFORM_ENV="${PLATFORM_ENV:-local}"
export API_ADDR="${API_ADDR:-127.0.0.1:8080}"
export PUBLISHER_ADDR="${PUBLISHER_ADDR:-127.0.0.1:8090}"
export PUBLISHER_URL="${PUBLISHER_URL:-http://localhost:8090}"
export DATA_DIR="${DATA_DIR:-./data/api}"
export PUBLISHER_ROOT="${PUBLISHER_ROOT:-./data/publisher}"
mkdir -p data/api data/publisher .bin
echo "Building Go services..."
go build -o .bin/sitehost-publisher ./services/publisher
go build -o .bin/sitehost-api ./apps/api
cleanup() { kill "${PUB_PID:-}" "${API_PID:-}" "${WEB_PID:-}" 2>/dev/null || true; }
trap cleanup EXIT INT TERM
./.bin/sitehost-publisher & PUB_PID=$!
./.bin/sitehost-api & API_PID=$!
if [ ! -d apps/web/node_modules ]; then (cd apps/web && npm install); fi
(cd apps/web && npm run dev) & WEB_PID=$!
echo ""
echo "SiteHost local:"
echo "  Dashboard  http://localhost:5173"
echo "  API        http://localhost:8080/healthz"
echo "  Publisher  http://localhost:8090/healthz  (sites at http://<slug>.localhost:8090)"
wait
