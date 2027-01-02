# 部署與維運

## 三個環境

| 環境 | 設定範本 | 組成 |
|------|----------|------|
| dev | `.env.example` | `compose.yaml` + `compose.dev.yaml`（假 AD、測試郵件、示範資料） |
| uat | `deploy/env/uat.env.example` | `compose.yaml` + `compose.https.yaml` + `compose.backup.yaml` |
| prod | `deploy/env/prod.env.example` | 同 uat |

每個環境的資料庫、附件、備份目的地、金鑰與 `.env` 都各自獨立。**dev 絕不寫入總部。**
用正式資料副本測 UAT 時，先換掉服務權杖並暫停同步。

## 首次部署（uat／prod）

1. 建置一次並標版本：`docker compose build api && docker tag oh-my-jira:local oh-my-jira:<版本>`。
   同一個映像先上 UAT，通過後原封不動上正式（`docker save`／`docker load`，或公司內部 registry）。
2. `cp deploy/env/<環境>.env.example .env && chmod 600 .env`，填入所有空值。
3. 權杖金鑰：`docker compose run --rm --no-deps api /usr/local/bin/api keys`。私鑰另行保管，不要與資料庫備份放在一起。
4. 備份目的地：把**另一台機器**的目錄掛載到本機（NFS 或 SMB），然後 `touch <掛載點>/.ohj-backup-target`。
5. 憑證：公司憑證放進 `deploy/certs/`，設 `OHJ_TLS_ARGS=/certs/fullchain.pem /certs/key.pem`。
   保留 `internal` 則由 Caddy 自簽，使用者端需信任它的根憑證。
6. `docker compose up -d`
7. 建立本地管理員（從標準輸入讀密碼）：`docker compose run --rm -T api /usr/local/bin/api create-admin <帳號>`
8. 檢查清單：`./deploy/check.sh`，全部「通過」才交付使用。

## 更新版本

1. 確認最近一次備份成功（管理頁或 `./deploy/check.sh`）。
2. 改 `.env` 的 `OHJ_IMAGE`，執行 `docker compose up -d`。資料庫遷移在啟動時自動套用。
3. 再跑一次 `./deploy/check.sh`。

遷移只往前。要退回舊版本，需依下節把資料庫還原到更新前。

## 備份

`backup` 服務每 10 分鐘把以下內容寫到 `OHJ_BACKUP_DIR`：

- `base/`：每 24 小時一份基礎備份，保留 7 份
- `wal/`：交易日誌（最長 10 分鐘切一段），自動清除早於最舊基礎備份者
- `attachments/`：新增的附件（只增不刪）

正常情況下主機毀損最多遺失約 20 分鐘。超過 1 小時沒有成功備份時，寄信到 `OHJ_OPS_EMAIL`（每天最多一封），管理頁同時標示。

不備份：OpenSearch（還原後自動重建）、`.env` 與權杖私鑰（請另行保管）。

## 還原

實體備份不能跨 CPU 架構，目標主機須與原主機相同（AMD64）。

1. 在新主機取得程式與映像，放回 `.env`，掛載備份目錄。
2. 確認資料庫與附件 volume 是空的（全新主機即是）。
3. `docker compose --profile restore run --rm restore`
   - 指定時間點：`OHJ_RESTORE_TIME='2027-01-31 09:00:00+08' docker compose --profile restore run --rm restore`
4. 看到「還原完成」後 `docker compose up -d`，再跑 `./deploy/check.sh`。
5. 搜尋索引由 worker 自動重建；重建完成前搜尋與看板的結果不完整。

時間必須帶時區。備份目的地綁定原資料庫：若還沒還原就啟動了服務，新的空資料庫不會寫入它（`backup` 記錄會出現錯誤）；
請 `docker compose down -v` 後重新還原。全新部署必須用新的備份目錄。

還原腳本在沒有追到最新的歸檔日誌時會失敗。只有確認可以接受遺失時，才設 `OHJ_RESTORE_ACCEPT_PARTIAL=true`。

還原會記錄「暫停回寫」標記（`app_state.writeback_hold`）。回寫在解除前不會寫入總部；解除方式見 [hq-writeback.md](hq-writeback.md)。

## 演練紀錄

2026-12-26，在單一 AMD64 Docker 主機上以示範資料：啟動完整服務、基礎備份後再新增議題與附件、刪除所有 volume、
只用備份目錄還原。19／19 張議題追回、附件內容一致、搜尋可用；另抽掉一段 WAL，確認還原以錯誤結束。
2026-12-27 追加：指定時間點還原 → 繼續寫入 → 再還原到最新，資料正確；未還原就啟動的空資料庫被拒絕寫入備份目的地。
這輪修掉三個會遺失資料的問題（時間點還原無法執行、空資料庫覆蓋備份、還原後新時間軸未歸檔）。
演練時務必包含「還原兩次」。

尚未做：在第二台實體主機、以正式規模資料計時還原（工作 12.4）。每季應重做一次演練。
