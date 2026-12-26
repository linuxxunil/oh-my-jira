#!/usr/bin/env bash
# 建立全新的 ohj_load 資料庫與索引、啟動 API 與 worker、灌資料並量測。
# 需要可拋棄的 PostgreSQL（OHJ_LOAD_ADMIN_URL）與 OpenSearch（OHJ_LOAD_OPENSEARCH_URL）。
set -euo pipefail
cd "$(dirname "$0")/../.."
ADMIN=${OHJ_LOAD_ADMIN_URL:-postgres://postgres:test@localhost:55432/postgres?sslmode=disable}
export OHJ_ENV=dev OHJ_COOKIE_SECURE=false OHJ_LISTEN=127.0.0.1:18090
export OHJ_DATABASE_URL=$(printf %s "$ADMIN" | sed -E "s#/postgres(\?|$)#/ohj_load\1#")
export OHJ_OPENSEARCH_URL=${OHJ_LOAD_OPENSEARCH_URL:-http://localhost:59200}
export OHJ_OPENSEARCH_INDEX=ohj-load
export OHJ_ATTACHMENT_DIR=$(mktemp -d)
mkdir -p data/bin && go build -o data/bin/ ./cmd/... ./scripts/loadtest
[ "${KEEP:-}" ] || {
  psql "$ADMIN" -qc 'DROP DATABASE IF EXISTS ohj_load WITH (FORCE)' -c 'CREATE DATABASE ohj_load'
  curl -s -XDELETE "$OHJ_OPENSEARCH_URL/ohj-load-*" >/dev/null || true
}
data/bin/api >data/api-load.log 2>&1 & API=$!
data/bin/worker >data/worker-load.log 2>&1 & WORKER=$!
trap 'kill $API $WORKER 2>/dev/null || true; rm -rf "$OHJ_ATTACHMENT_DIR"' EXIT
for _ in $(seq 60); do curl -sf http://127.0.0.1:18090/healthz >/dev/null && break; sleep 0.5; done
[ "${KEEP:-}" ] || data/bin/loadtest -seed -db "$OHJ_DATABASE_URL"
sleep 30
data/bin/loadtest -duration 3m "$@"
data/bin/loadtest -duration 1m -think 0 "$@"
