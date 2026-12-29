# oh-my-jira

本地部署的議題追蹤系統：專案與議題、JQL 搜尋、看板與 sprint、版本、階層結構（Structure）、wiki 語法。
介面支援繁體中文與英文。與總部 Jira 的匯入和同步尚未實作。

## 本機啟動（示範環境）

需要 Docker 與 Docker Compose v2.20 以上，建議至少 8 GB 可用記憶體。

```bash
git clone https://github.com/linuxxunil/oh-my-jira.git
cd oh-my-jira
cp .env.example .env
docker compose -f compose.yaml -f compose.dev.yaml up --build -d
docker compose -f compose.yaml -f compose.dev.yaml logs -f seed   # 看到「示範資料建立完成」即可
```

開啟 <http://localhost:8080>。以下帳號僅存在於示範環境：

| 帳號 | 密碼 | 說明 |
|------|------|------|
| `admin` | `admin-password-1` | 本地系統管理員 |
| `amy` | `amy-pass` | 假 AD 使用者，DEMO 專案成員 |
| `bob` | `bob-pass` | 假 AD 使用者，DEMO 專案成員 |

通知郵件收在 <http://localhost:8025>，不會真的寄出。

停止：`docker compose -f compose.yaml -f compose.dev.yaml down`。加 `-v` 會一併刪除所有資料。

`compose.dev.yaml` 只給本機示範使用。UAT 與正式環境只用 `compose.yaml`，各自有獨立的 `.env`、資料庫、附件與金鑰。
建立第一個管理員：`docker compose run --rm -T api /usr/local/bin/api create-admin <帳號>`（從標準輸入讀密碼）。

## 開發與測試

需要 Go 1.27、Node 22、PostgreSQL 17 與 OpenSearch 3。

```bash
export OHJ_TEST_DATABASE_URL='postgres://postgres:test@localhost:55432/postgres?sslmode=disable'
export OHJ_TEST_OPENSEARCH_URL=http://localhost:59200   # 未設定時略過搜尋相關測試
make test   # go vet／test、前端型別檢查與單元測試
make e2e    # Playwright 端對端測試
```

## 文件

- `docs/acceptance.md`：驗收清單、截圖與未實測項目
- `docs/operations.md`：部署、備份與還原
- `docs/jql.md`：支援的 JQL 語法
- `docs/hq-import.md`：總部匯入（尚未對真實總部實測；示範環境內建模擬總部）
- `docs/hq-writeback.md`：回寫總部（尚未對真實總部實測，預設關閉）
- `docs/workflow-verification.md`：workflow 重建與驗收
- `docs/structure-rebuild.md`：手動重建 Structure
- `docs/load-test.md`：負載測試方式與結果
- `openspec/changes/add-local-jira-system/`：規格、設計與工作清單
