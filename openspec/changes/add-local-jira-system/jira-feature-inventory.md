# Jira 功能盤點與範圍

查閱日期 2026-12-03。標記：**已查**＝讀過官方頁面（部分為 11.3 版文件）；**未查**＝依一般知識列出，實作前需對照總部實際畫面確認。本清單不保證涵蓋 Jira 全部功能。

| 領域 | 功能 | 查證 | 本次範圍 |
|---|---|---|---|
| Issue | 建立、編輯、子任務、轉換、附件、工時、估計、標記、排序 | 已查（目錄層級） | 納入 |
| Issue | 移動、複製、封存、列印卡片、Smart Commits | 部分已查 | 不納入 |
| 協作 | 留言、提及、關注、投票、歷史 | 部分已查 | 納入 |
| 欄位與畫面 | 自訂欄位、畫面、欄位設定、各類 scheme | 部分已查 | 簡化後納入 |
| Workflow | 狀態、單向與全域轉換、條件、驗證器、後置動作、屬性、scheme、草稿發布、匯入匯出 | 已查（11.3） | 納入（無屬性與匯入匯出） |
| Workflow | 開發工具 triggers、Perforce 等後置動作、webhook | 已查（11.3） | 不納入 |
| 搜尋 | 快速、基本、JQL、篩選器、匯出、批次變更 | 已查（11.3） | 納入（JQL 子集） |
| 敏捷 | Scrum／Kanban、backlog、sprint、版本、WIP | 已查（9.12） | 納入 |
| 報表 | Dashboard、gadget、wallboard | 已查（11.3） | 不納入（後續） |
| 報表 | Burndown 以外的敏捷報表 | 未查 | 不納入（後續） |
| 權限 | 全域、專案、issue 安全層級 | 已查（11.3） | 簡化後納入 |
| 通知 | 通知 scheme、郵件 | 部分已查 | 簡化後納入 |
| Automation | 觸發、條件、動作、smart values | 觸發已查 | 不納入（若總部流程依賴規則，需另列需求） |
| Advanced Roadmaps | 跨專案規劃、沙盒 | 已查（9.12） | 不納入（僅 Parent Link） |
| 管理 | 使用者目錄、LDAP／SSO、稽核日誌、系統匯入匯出 | 未查 | LDAP／AD 登入與基本稽核（不含 SSO） |
| 其他 | Service Management、Marketplace 外掛 | 未查 | 不納入 |
| Structure | 拖放、產生器（insert／extend／filter／group／sort）、公式、權限、歷史 | 已查（DC 目錄與部分頁面） | 納入 |
| Structure | Effectors、Gantt、活動串流 | 部分已查 | 不納入 |

## 來源

- https://confluence.atlassian.com/spaces/JIRASOFTWARESERVER0912/overview
- https://confluence.atlassian.com/jirasoftwareserver0912/working-with-issues-1346049816.html
- https://confluence.atlassian.com/jirasoftwareserver0912/leading-an-agile-project-1346048814.html
- https://confluence.atlassian.com/jirasoftwareserver0912/discover-advanced-roadmaps-for-jira-1346049282.html
- https://confluence.atlassian.com/adminjiraserver/working-with-workflows-938847362.html
- https://confluence.atlassian.com/adminjiraserver/advanced-workflow-configuration-938847443.html
- https://confluence.atlassian.com/jirasoftwareserver/searching-for-issues-939938681.html
- https://confluence.atlassian.com/jirasoftwareserver/configuring-dashboards-939939002.html
- https://confluence.atlassian.com/jirasoftwareserver/permissions-overview-939938996.html
- https://confluence.atlassian.com/automation/jira-automation-triggers-993924804.html
- https://confluence.atlassian.com/enterprise/using-personal-access-tokens-1026032365.html
- https://docs.atlassian.com/software/jira/docs/api/REST/9.12.0/
- https://help.tempo.io/structure-dc/latest/
- https://help.tempo.io/structure-dc/latest/generators
- https://help.tempo.io/structure-dc/latest/structure-rest-api-reference
- https://help.tempo.io/structure-dc/latest/forest-resource
