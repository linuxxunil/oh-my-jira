#!/bin/sh
# 週期性把資料庫（基礎備份＋WAL）與附件複製到 /backup（另一台機器的掛載點）。
set -u
export PGHOST=/var/run/postgresql PGUSER=ohj PGDATABASE=ohj
INTERVAL=${OHJ_BACKUP_INTERVAL:-600}
BASE_EVERY=${OHJ_BACKUP_BASE_HOURS:-24}
KEEP=${OHJ_BACKUP_KEEP:-7}
DEST=/backup

mkdir -p /spool/wal /spool/base
chown postgres:postgres /spool /spool/wal

log() { echo "$(date -Iseconds) $*"; }

# copy_new 把 src 裡目的地沒有（或大小不同）的檔案複製到 dst；先寫暫存檔再改名。
copy_new() {
  src=$1 dst=$2
  mkdir -p "$dst"
  (cd "$src" && find . -type f ! -name '.*' -exec stat -c '%s %n' {} + | sort) >/tmp/src.list || return 1
  (cd "$dst" && find . -type f ! -name '.*' -exec stat -c '%s %n' {} + | sort) >/tmp/dst.list || return 1
  comm -23 /tmp/src.list /tmp/dst.list | cut -d' ' -f2- | while IFS= read -r f; do
    mkdir -p "$dst/$(dirname "$f")" && cp "$src/$f" "$dst/$f.part" && mv "$dst/$f.part" "$dst/$f" || exit 1
  done
}

# ship_wal 複製已歸檔的 WAL，成功後才從本機暫存區移除。
ship_wal() {
  find /spool/wal -type f ! -name '.*' | while IFS= read -r f; do
    name=$(basename "$f")
    if [ -f "$DEST/wal/$name" ] && ! cmp -s "$f" "$DEST/wal/$name"; then
      log "錯誤：備份中已有內容不同的 $name，不覆蓋"
      exit 1
    fi
    cp "$f" "$DEST/wal/.$name" && mv "$DEST/wal/.$name" "$DEST/wal/$name" && rm "$f" || exit 1
  done
}

sql() { psql -qAt -v ON_ERROR_STOP=1 -c "$1"; }

base_backup() {
  # 最近一份基礎備份未超過期限就略過
  [ -n "$(find "$DEST/base" -mindepth 1 -maxdepth 1 -name '2*' -mmin -$((BASE_EVERY * 60)) 2>/dev/null)" ] && return 0
  ts=$(date -u +%Y%m%dT%H%M%SZ)
  rm -rf /spool/base/* "$DEST"/base/.tmp-*
  start=$(sql 'SELECT pg_walfile_name(pg_current_wal_lsn())') || return 1
  pg_basebackup -D "/spool/base/$ts" -Ft -z -Xstream --checkpoint=fast || return 1
  echo "$start" >"/spool/base/$ts/start_wal"
  cp -r "/spool/base/$ts" "$DEST/base/.tmp-$ts" || return 1
  mv "$DEST/base/.tmp-$ts" "$DEST/base/$ts" && touch "$DEST/base/$ts" || return 1
  rm -rf "/spool/base/$ts"
  log "基礎備份完成 $ts"
}

prune() {
  ls -1d "$DEST"/base/2* 2>/dev/null | sort -r | tail -n +$((KEEP + 1)) | while read -r old; do rm -rf "$old"; done
  oldest=$(ls -1d "$DEST"/base/2* 2>/dev/null | sort | head -n 1)
  [ -n "$oldest" ] && pg_archivecleanup "$DEST/wal" "$(cat "$oldest/start_wal")"
}

cycle() {
  # 標記檔防止掛載遺失時默默寫到本機磁碟
  [ -f "$DEST/.ohj-backup-target" ] || { log "錯誤：備份目的地沒有 .ohj-backup-target（未掛載？）"; return 1; }
  mkdir -p "$DEST/base" "$DEST/wal" "$DEST/attachments"
  # 一個目的地只屬於一個資料庫：忘了還原就啟動的空資料庫不可覆蓋既有備份
  id=$(sql 'SELECT system_identifier FROM pg_control_system()') || return 1
  [ -f "$DEST/system_id" ] || echo "$id" >"$DEST/system_id" || return 1
  [ "$(cat "$DEST/system_id")" = "$id" ] || { log "錯誤：此目的地是另一個資料庫的備份。要還原請依 docs/operations.md；全新部署請換一個目錄"; return 1; }
  base_backup || return 1
  ship_wal || return 1
  copy_new /attachments "$DEST/attachments" || return 1
  failing=$(sql 'SELECT coalesce(last_failed_time > coalesce(last_archived_time, $$-infinity$$), false) FROM pg_stat_archiver') || return 1
  [ "$failing" = f ] || { log "錯誤：PostgreSQL WAL 歸檔失敗中"; return 1; }
  prune
  sql "INSERT INTO app_state(key,value) VALUES('backup_last_success', now()::text)
       ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()" || return 1
}

while true; do
  if cycle; then log "備份完成"; else log "備份失敗"; fi
  sleep "$INTERVAL"
done
