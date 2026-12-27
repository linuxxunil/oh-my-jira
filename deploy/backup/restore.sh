#!/bin/sh
# 從 /backup 還原到空的資料庫與附件 volume。可用 OHJ_RESTORE_TIME 指定時間點。
set -eu
DEST=/backup
PGDATA=/var/lib/postgresql/data

[ -z "$(ls -A "$PGDATA" 2>/dev/null)" ] || { echo "錯誤：資料庫 volume 不是空的，拒絕覆蓋"; exit 1; }
base=$(ls -1d "$DEST"/base/2* | sort | tail -n 1)
if [ -n "${OHJ_RESTORE_TIME:-}" ]; then
  # 取指定時間之前的最後一份基礎備份
  # busybox date 不認時區，自行換算成 UTC
  parsed=$(printf %s "$OHJ_RESTORE_TIME" | sed -nE 's/^([0-9]{4}-[0-9]{2}-[0-9]{2}) ([0-9]{2}:[0-9]{2}:[0-9]{2})(\.[0-9]+)?([+-])([0-9]{2})(:?([0-9]{2}))?$/\1 \2|\4|\5|\7/p')
  [ -n "$parsed" ] || { echo "錯誤：時間格式須為 'YYYY-MM-DD HH:MM:SS+08'（要帶時區）"; exit 1; }
  IFS='|' read -r local sign hh mm <<EOF
$parsed
EOF
  offset=$(( ${hh#0} * 3600 + 10#${mm:-0} * 60 ))
  [ "$sign" = + ] || offset=$((-offset))
  want=$(date -u -d "@$(( $(date -u -d "$local" +%s) - offset ))" +%Y%m%dT%H%M%SZ)
  base=$(ls -1d "$DEST"/base/2* | sort | awk -F/ -v w="$want" '$NF <= w' | tail -n 1)
  [ -n "$base" ] || { echo "錯誤：沒有早於該時間的基礎備份"; exit 1; }
fi
echo "使用基礎備份 $base"
tar -xzf "$base/base.tar.gz" -C "$PGDATA"
tar -xzf "$base/pg_wal.tar.gz" -C "$PGDATA/pg_wal"
# 備份目的地的檔案可能只有 root 能讀，而復原由 postgres 執行：先複製到暫存區。
# 讀不到時 PostgreSQL 會當成 WAL 到此為止而靜默遺失資料，所以在這裡就要失敗。
STAGE=$PGDATA/restore_wal
mkdir -p "$STAGE"
cp "$DEST"/wal/* "$STAGE/"
# 有新時間軸的日誌卻缺它的 .history 時，復原會默默走舊時間軸
for timeline in $(ls "$STAGE" | grep -E '^[0-9A-F]{24}$' | cut -c1-8 | sort -u); do
  [ "$timeline" = 00000001 ] || [ -f "$STAGE/$timeline.history" ] || { echo "錯誤：備份缺少 $timeline.history，無法完整還原"; exit 1; }
done
{
  echo "restore_command = 'cp $STAGE/%f %p'"
  echo "recovery_target_action = 'promote'"
  [ -z "${OHJ_RESTORE_TIME:-}" ] || echo "recovery_target_time = '$OHJ_RESTORE_TIME'"
} >>"$PGDATA/postgresql.auto.conf"
touch "$PGDATA/recovery.signal"
chown -R postgres:postgres "$PGDATA"
chmod 700 "$PGDATA"

cp -a "$DEST/attachments/." /attachments/
chown -R 65532:65532 /attachments

# 啟動一次完成復原，並暫停回寫直到與總部對帳
# 歸檔保持開啟但讓它失敗：待歸檔檔案（尤其新時間軸的 .history）會留下，由正式服務補送。
# 若關閉歸檔，.history 永遠不會進備份，下一次還原會走回舊時間軸而遺失資料。
gosu postgres pg_ctl -D "$PGDATA" -o "-c listen_addresses= -c archive_mode=on -c archive_command=false" -w -t 3600 start
until [ "$(psql -h /var/run/postgresql -U ohj -d ohj -qAt -c 'SELECT pg_is_in_recovery()')" = f ]; do sleep 2; done
# 沒有指定時間點時，必須追到最新的歸檔檔案（比對時忽略時間軸編號）
if [ -z "${OHJ_RESTORE_TIME:-}" ]; then
  # 檔名前 8 碼是時間軸：只看最新時間軸，指定時間點還原後舊時間軸留下的較新檔案不算
  newest=$(ls "$STAGE" | grep -E '^[0-9A-F]{24}$' | sort | tail -n 1 | cut -c9-)
  replayed=$(psql -h /var/run/postgresql -U ohj -d ohj -qAt -c 'SELECT pg_walfile_name(pg_last_wal_replay_lsn())' | cut -c9-)
  if [ "$(printf '%s\n%s\n' "$newest" "$replayed" | sort | tail -n 1)" != "$replayed" ] && [ "${OHJ_RESTORE_ACCEPT_PARTIAL:-}" != true ]; then
    echo "錯誤：只重播到 $replayed，備份中最新為 $newest。資料不完整，請檢查備份；確定要接受請設 OHJ_RESTORE_ACCEPT_PARTIAL=true"
    gosu postgres pg_ctl -D "$PGDATA" -w stop
    exit 1
  fi
fi
psql -h /var/run/postgresql -U ohj -d ohj -v ON_ERROR_STOP=1 -qAt <<'SQL'
INSERT INTO app_state(key,value) VALUES('writeback_hold', 'restored ' || now()::text)
  ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now();
DELETE FROM app_state WHERE key IN ('backup_last_success','backup_expected_since','backup_alerted_at','search_rebuild_target');
SELECT 'issues=' || count(*) FROM issues;
SQL
gosu postgres pg_ctl -D "$PGDATA" -w stop
rm -rf "$STAGE"
# 還原後的復原參數只用一次
sed -i '/^restore_command\|^recovery_target/d' "$PGDATA/postgresql.auto.conf"
echo "還原完成。啟動服務後搜尋索引會自動重建。"
