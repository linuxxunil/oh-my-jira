# Proposal

## Why

總部 Jira Server 9.x 使用人數多且距離使用區遠，操作緩慢並常卡住。需要一套部署在就近伺服器、操作貼近 Jira 的系統供日常使用，並定期把資料同步回總部保存。

本變更依先前討論的決定從零重新開發。前一次實作在未實測總部 API 的情況下完成匯入與回寫，因此本次把總部實測列為相關功能的開工前提。

## What Changes

- 新增一套自建的類 Jira Web 系統，正式運行後使用者只在本系統操作。
- Issue 管理：專案、類型、自訂欄位、留言、附件、工時、連結、關注、投票、歷史、通知；issue 任何人都不能刪除，誤建且未回寫者可作廢。
- 介面：Jira 的版面與操作、飛書風格視覺、繁體中文與英文可切換。
- Workflow：本地引擎，依總部可讀取的資料重建後由人工補齊與確認。
- Structure：多層父子樹、手動排列、產生器、彙總與公式欄位；同時支援 Sub-task、Epic Link、Parent Link 與 issue link。
- 登入：公司 LDAP／AD，另保留本地管理員備援帳號。
- 搜尋：快速與基本搜尋、JQL 子集、篩選器、批次變更、CSV 匯出。
- 敏捷：Scrum 與 Kanban 看板、backlog、sprint、版本、泳道、快速篩選、burndown。
- 總部匯入：以使用者自行建立的權杖把可讀取的資料匯入本地。
- 總部同步：先提供僅回寫加衝突偵測，再提供完整雙向同步；兩邊都改過的欄位由人工決定。
- 資料保護：最多遺失 1 小時資料、4 小時內恢復。

範圍是全部功能，連續開發、最後一次驗收。導入仍採試點：先 1 個團隊、1～2 個專案，穩定後再擴大。

本次不做：Jira Service Management、Automation、Advanced Roadmaps（僅支援 Parent Link）、自訂 dashboard 與 gadget、burndown 以外的敏捷報表、Marketplace 外掛相容、SSO、兩邊同時日常使用、issue 移動／複製／封存／列印、Smart Commits、深色模式。盤點見 `jira-feature-inventory.md`。

## Capabilities

### New Capabilities
- `user-access`: 帳號、登入、群組、專案角色、權限與總部權杖保管
- `user-interface`: 版面、快捷鍵、視覺風格與介面語言
- `issue-tracking`: 專案、issue、欄位、協作內容、歷史與通知
- `workflow`: 狀態、轉換、規則、對應與從總部重建
- `issue-structure`: 多層父子階層、Structure 檢視、產生器、彙總
- `search`: 快速與基本搜尋、JQL 子集、篩選器、匯出
- `agile-boards`: Scrum／Kanban 看板、backlog、sprint、版本、burndown
- `hq-import`: 連線總部、選擇範圍、匯入與完整性報告
- `hq-sync`: 變更偵測、回寫、雙向同步、衝突處理、排程與報告
- `data-protection`: 備份、復原目標與還原演練

### Modified Capabilities

（無，目前沒有既有規格。）

## Impact

- 全新專案：Go 後端、React 前端、PostgreSQL、OpenSearch，以 Docker Compose 部署於 AMD64 主機（8 核、16 GB、SSD）。
- 容量目標：100 人同時使用、20 萬張 issue。
- 依賴公司 LDAP／AD、郵件伺服器，以及一台放備份的第二主機。
- 依賴總部 Jira Server 9.x REST API 與個人存取權杖；Structure REST API 能否以權杖存取尚待實測。
- 總部端影響：回寫會以權杖擁有者身分寫入，可能觸發通知信與後置動作。目前只具備唯讀探測的條件，寫入實測待總部同意與測試專案。
- 本版本庫是公開的：權杖、總部網址、專案 key、人名、實測報告與截圖都不得提交。
