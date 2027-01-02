# 驗收文件

範圍：本地功能，以及對**模擬總部**的匯入、workflow 重建與回寫預覽。
**與真實總部的任何互動都尚未實測**，雙向同步目前只有手動的合併與回寫（見文末）。

## 啟動

依 [README](../README.md#本機啟動示範環境)：

```bash
cp .env.example .env
docker compose -f compose.yaml -f compose.dev.yaml up --build -d
```

開啟 <http://localhost:8080>。帳號：`admin`／`admin-password-1`、`amy`／`amy-pass`、`bob`／`bob-pass`。示範資料在 `DEMO` 專案，全部虛構。

## 驗收清單

每項請照做後勾選；不符合處請記下畫面、步驟與期望。

### 帳號與權限

- [ ] 三個帳號都能登入；登出後開任何頁面都回登入畫面
- [ ] `admin` 在專案「成員」加入或移除成員；被移除者看不到該專案與其議題
- [ ] 「管理」頁可停用帳號、建立群組

### 議題

- [ ] 按「建立」或鍵盤 `c` 建立議題；必填欄位留空會提示
- [ ] 就地編輯、指派、留言（含 `@` 提及）、附件、工時、連結、子任務、關注、投票
- [ ] wiki 語法的標題、清單、表格、程式碼區塊顯示正確
- [ ] 歷史頁籤列出每次變更
- [ ] 兩個瀏覽器同時改同一欄位，後送出者收到衝突提示
- [ ] `amy` 被指派時，通知鈴鐺出現、<http://localhost:8025> 收到信

![議題](acceptance/01-issue.png)
![建立議題](acceptance/02-create.png)

### 搜尋

- [ ] 右上角快速搜尋：中文關鍵字、議題編號
- [ ] 基本搜尋與 JQL 互相切換；支援語法見 [jql.md](jql.md)；不支援的語法有錯誤提示
- [ ] 儲存篩選器並分享給專案，另一帳號看得到
- [ ] 勾選多筆做批次變更，失敗者逐筆列出原因
- [ ] 匯出 CSV，用 Excel 開啟中文正常

![搜尋](acceptance/03-search.png)

### 看板、Sprint、版本

- [ ] 拖卡到別欄會執行對應的轉換；需要填欄位的轉換先開視窗
- [ ] 看板設定：欄位對應狀態、WIP 上限（超過只標示）、依 Epic 或指派人分泳道、快速篩選
- [ ] Backlog 拖放排序、拖入 sprint；開始與完成 sprint（有未完成項目時須選去向）
- [ ] Burndown 在完成、重開、改估計、中途加入時於當下反映
- [ ] 專案的版本頁：進度、發布（有未完成項目時可移到其他版本）、封存

![看板](acceptance/04-board.png)
![Backlog](acceptance/05-backlog.png)
![Burndown](acceptance/06-burndown.png)
![版本](acceptance/08-versions.png)

### 結構（階層樹）

- [ ] 手動加入議題與資料夾，拖放調整；`Alt+方向鍵` 移動與縮排
- [ ] 產生器：插入（JQL）、展開（關係）、群組、排序、篩選
- [ ] 在 Epic 展開下把 Story 拖到另一個 Epic，議題的 Epic 欄位跟著改
- [ ] 雙擊儲存格編輯；彙總與公式欄位；同一議題在樹中出現兩次只計一次
- [ ] 歷史與復原

![結構](acceptance/07-structure.png)

### Workflow 與管理

- [ ] `admin` 複製流程、改轉換與規則、存草稿、發布；移除使用中的狀態時要求指定去向
- [ ] 「管理」頁顯示搜尋索引狀態並可重建

![Workflow](acceptance/09-workflow.png)
![管理](acceptance/10-admin.png)

### 介面

- [ ] 右上角切換中英文；鍵盤 `?` 顯示快捷鍵
- [ ] 非正式環境頂端有醒目的環境標示
- [ ] 版面與操作是否接近熟悉的 Jira（主觀項，請寫下差異）

![英文介面](acceptance/11-english.png)

### 部署與資料保護（需要另一台機器，依 [operations.md](operations.md)）

- [ ] `./deploy/check.sh` 全部通過
- [ ] 中斷備份超過 1 小時收到告警信
- [ ] 依文件在另一台 AMD64 主機還原成功

## 總部匯入與回寫（模擬總部）

示範環境內建一個模擬總部（`devhq`），資料全部虛構，專案代碼 `HQD`。以 `admin` 操作。

- [ ] 管理 → 總部匯入，輸入 `HQD`，按「預覽」：顯示議題 5 筆、附件 1 個
- [ ] 按「開始匯入」：議題成功 4、略過 1；「明細」列出受限議題與受限留言
- [ ] `HQD-2` 有描述、留言、附件、子任務、自訂欄位「客戶」；看不到限定角色的留言
- [ ] 看板「總部 Scrum」有三欄與進行中的 Sprint 1
- [ ] `bob` 登入看不到 `HQD`（匯入的專案沒有成員）
- [ ] 按「重建 workflow」：Workflow 頁出現三個「HQD …（總部重建）」草稿，每個轉換標示依據
- [ ] 依 [workflow-verification.md](workflow-verification.md) 確認未驗證項目、發布，到專案設定指定給類型；之後 `HQD-2` 出現轉換按鈕
- [ ] 再按一次「開始匯入」：不產生重複資料
- [ ] 改 `HQD-2` 的標題，在「回寫總部」按「回寫預覽」：列出該欄位為「將寫入」
- [ ] 開發環境的「回寫」按鈕不可按
- [ ] 改 `HQD-2` 的標題，開 <http://localhost:18090/demo/change> 讓模擬總部也改它，按「合併總部變更」：
      「同步衝突」列出摘要，優先序直接變成總部的 Medium；按「採用總部」後衝突消失
- [ ] 完成 Sprint 1、發布版本 `1.0`、改專案名稱後再匯入一次：這些本地修改都還在
- [ ] 在 `HQD` 新建議題（編號 `HQD-L1`）並排進 sprint：看板上看得到

![總部匯入](acceptance/12-import.png)
![匯入的議題](acceptance/14-imported-issue.png)
![匯入的看板](acceptance/15-imported-board.png)
![回寫](acceptance/13-writeback.png)
![同步衝突](acceptance/16-conflicts.png)

## 已自動驗證

Go 單元與 API 測試、前端單元測試、11 個 Playwright 端對端情境；負載測試見 [load-test.md](load-test.md)；
還原演練見 [operations.md](operations.md#演練紀錄)。

## 未實測

- **真實的總部 Jira**：匯入、workflow 重建、回寫只對模擬總部測過；模擬總部依公開文件行為撰寫。
- **真實的 AD／LDAP**：只對測試用的假 LDAP 驗證過。
- **真實的郵件伺服器**：只對 Mailpit 驗證過。
- **ARM64**：映像可建置，未在 ARM 主機執行。
- **正式硬體的負載與還原時間**：負載測試在單一 4 核開發機，不是目標的 8 核主機；未在第二台實體主機計時還原。
- **公司憑證與瀏覽器相容性**：HTTPS 只用自簽憑證驗證；介面只用 Chromium 測過。

## 未完成

| 工作 | 內容 | 等待 |
|------|------|------|
| 1.2～1.4 | 總部 API 探測與依結果修正規格 | 您執行探測腳本；寫入探測另需總部同意與測試專案 |
| 9.x | 匯入已實作，待依實測校正；Structure 需手動重建 | 1.3 |
| 10.x | 僅回寫模式的核心已實作，缺漏見 [hq-writeback.md](hq-writeback.md) | 1.3、1.4 |
| 11.x | 合併與衝突解決已實作（僅模擬總部）；Structure 同步、逾期通知、排程未做 | 1.3、1.4 |
| 12.3、12.4 | 正式硬體負載測試、第二台主機還原 | 硬體 |
| 14.1、14.3 | 匯入到同步的完整驗收 | 9～11 |

回寫**預設關閉**，開發環境無法寫入；開啟條件見 [hq-writeback.md](hq-writeback.md)。
