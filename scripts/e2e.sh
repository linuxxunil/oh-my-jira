#!/usr/bin/env bash
# 端對端測試：建置前端與 API，對全新的測試資料庫執行 Playwright。
# 需要 PostgreSQL（OHJ_E2E_ADMIN_URL）與 OpenSearch（OHJ_E2E_OPENSEARCH_URL）。
set -euo pipefail
cd "$(dirname "$0")/.."
ADMIN=${OHJ_E2E_ADMIN_URL:-postgres://postgres:test@localhost:55432/postgres?sslmode=disable}
export OHJ_ENV=dev OHJ_COOKIE_SECURE=false OHJ_LISTEN=127.0.0.1:18080
export OHJ_DATABASE_URL=$(printf %s "$ADMIN" | sed -E "s#/postgres(\?|$)#/ohj_e2e\1#")
export OHJ_OPENSEARCH_URL=${OHJ_E2E_OPENSEARCH_URL:-http://localhost:59200}
export OHJ_OPENSEARCH_INDEX=ohj-e2e
export OHJ_ATTACHMENT_DIR=$(mktemp -d)
export OHJ_E2E_URL=http://127.0.0.1:18080
psql "$ADMIN" -qc 'DROP DATABASE IF EXISTS ohj_e2e WITH (FORCE)' -c 'CREATE DATABASE ohj_e2e'
curl -s -XDELETE "$OHJ_OPENSEARCH_URL/ohj-e2e*" >/dev/null || true
[ "${SKIP_BUILD:-}" ] || (cd web && npm run build >/dev/null)
mkdir -p data/bin && go build -o data/bin/ ./cmd/...
if [ -f scripts/e2e-seed.sh ]; then . scripts/e2e-seed.sh; fi
data/bin/api >data/api-e2e.log 2>&1 & API=$!
data/bin/worker >data/worker-e2e.log 2>&1 & WORKER=$!
trap 'kill $API $WORKER 2>/dev/null || true; rm -rf "$OHJ_ATTACHMENT_DIR"' EXIT
for _ in $(seq 60); do curl -sf "$OHJ_E2E_URL/healthz" >/dev/null && break; sleep 0.5; done
(cd web && npx playwright test "$@")
