#!/usr/bin/env bash
# 部署檢查清單：在 repo 根目錄執行，逐項回報；有任何一項失敗則結束碼非 0。
set -uo pipefail
cd "$(dirname "$0")/.."
fail=0
ok() { echo "  通過  $1"; }
bad() { echo "  失敗  $1"; fail=1; }
check() { if eval "$2" >/dev/null 2>&1; then ok "$1"; else bad "$1"; fi; }
val() { sed -n "s/^$1=//p" .env | tail -n 1; }

[ -f .env ] || { echo "找不到 .env"; exit 1; }
check ".env 權限為 600" '[ "$(stat -c %a .env)" = 600 ]'
check "OHJ_ENV 為 uat 或 prod" '[[ "$(val OHJ_ENV)" =~ ^(uat|prod)$ ]]'
check "資料庫密碼至少 16 字且非範例值" 'p=$(val OHJ_DB_PASSWORD); [ ${#p} -ge 16 ] && [ "$p" != change-me ]'
check "Cookie 僅限 HTTPS" '[ "$(val OHJ_COOKIE_SECURE)" != false ]'
check "網址為 https" '[[ "$(val OHJ_BASE_URL)" == https://* ]]'
check "映像指定版本標籤" 'i=$(val OHJ_IMAGE); [[ "$i" == *:?* && "$i" != *:latest && "$i" != *:local ]]'
check "目錄服務使用 LDAPS 或 StartTLS" '[[ "$(val OHJ_LDAP_URL)" == ldaps://* || "$(val OHJ_LDAP_STARTTLS)" == true ]]'
check "已設定郵件伺服器與維運信箱" '[ -n "$(val OHJ_SMTP_ADDR)" ] && [ -n "$(val OHJ_OPS_EMAIL)" ]'
check "compose 設定可解析" 'docker compose config -q'
check "未啟用示範元件" '! docker compose config --services | grep -qxE "devldap|seed|mail"'
check "備份目的地已掛載且有標記檔" '[ -f "$(val OHJ_BACKUP_DIR)/.ohj-backup-target" ]'
check "備份目的地與本機資料不在同一檔案系統" '[ "$(stat -c %d "$(val OHJ_BACKUP_DIR)")" != "$(stat -c %d .)" ]'
for s in db search api worker proxy backup; do
  check "服務 $s 執行中" "docker compose ps --status running --services | grep -qx $s"
done
check "API 健康檢查" 'docker compose exec -T api /usr/local/bin/api health'
check "HTTPS 可連線" 'curl -fsk --resolve "$(val OHJ_DOMAIN):$(val OHJ_HTTPS_PORT | grep . || echo 443):127.0.0.1" "https://$(val OHJ_DOMAIN):$(val OHJ_HTTPS_PORT | grep . || echo 443)/healthz"'
check "最近 1 小時內有成功備份" '[ "$(docker compose exec -T db psql -U ohj -d ohj -qAt -c "SELECT count(*) FROM app_state WHERE key='\''backup_last_success'\'' AND updated_at > now() - interval '\''1 hour'\''")" = 1 ]'
exit $fail
