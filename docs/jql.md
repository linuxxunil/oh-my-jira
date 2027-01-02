# 支援的 JQL

不在下列清單中的欄位、運算子或函式會回報錯誤並指出是哪一部分，不會忽略後回傳部分結果。

## 語法

- `AND`、`OR`、`NOT`、括號
- `=` `!=` `>` `>=` `<` `<=` `~` `!~` `in (...)` `not in (...)` `is empty` `is not empty`（`= EMPTY` 同 `is empty`）
- `ORDER BY 欄位 [ASC|DESC], ...`
- 不支援：`was`、`changed`

`!=` 與 `not in` 依 Jira 慣例**不包含空值**（`assignee != amy` 不含未指派）。

## 欄位

| 欄位 | 運算子 | 備註 |
|---|---|---|
| `project` | = != in not in | 代碼或名稱 |
| `key`、`issuekey`、`id` | = != in not in > >= < <= | 含暫時編號；比較僅限同一專案代碼 |
| `type`、`issuetype` | = != in not in | |
| `status`、`statusCategory` | = != in not in | 分類：`"To Do"`、`"In Progress"`、`Done` |
| `resolution` | = != in not in is | `Unresolved` 代表未解決 |
| `priority` | = != in > >= < <= is | 越高越大 |
| `assignee`、`reporter`、`creator` | = != in not in is | 帳號、總部帳號或顯示名稱 |
| `labels` | = != in not in is | 不分大小寫 |
| `component`、`fixVersion`、`affectedVersion` | = != in not in is | |
| `created`、`updated`、`resolved` | = != > >= < <= is | |
| `due`、`duedate` | = != > >= < <= is | 只比日期 |
| `summary`、`description`、`environment`、`comment`、`text` | ~ !~ | `text` 含上述全部與自訂文字欄位 |
| `sprint` | = != in not in is | 名稱、ID 或 `openSprints()`、`closedSprints()`、`futureSprints()` |
| `parent`、`"Epic Link"`、`"Parent Link"` | = != in not in is | 值為 issue 編號 |
| 自訂欄位 | 依類型 | 用欄位名稱或 `cf[編號]` |

排序欄位：`rank` `key` `project` `priority` `status` `type` `assignee` `reporter` `created` `updated` `resolved` `due` `summary`。未指定時為 `created DESC`。

## 文字比對

`~` 是**子字串比對**（中文不需斷詞）、不分大小寫。多個詞以空白分隔，全部都要符合；要比對連續片語用 `summary ~ "\"頁面 跑版\""`。
與總部 Jira 不同：總部以單字索引比對（例如 `~ "log"` 找不到 `LoginPage`，本系統找得到）。

## 函式與日期

- `currentUser()`、`membersOf("群組")`
- `releasedVersions()`、`unreleasedVersions()`
- `now()`、`startOfDay()`／`endOfDay()`、`startOfWeek()`／`endOfWeek()`（週一起算）、`startOfMonth()`、`startOfYear()` 與對應的 `endOf…`，可帶位移，例如 `startOfMonth(-1)`、`startOfDay("-2d")`
- 相對時間：`-1w`、`-3d`、`-4h 30m`（w d h m）
- 日期：`2026-01-31`、`2026/01/31 14:00`。只寫日期代表當天 00:00，因此 `created <= "2026-01-31"` 不含當天白天（與 Jira 相同）。
- 時區由 `OHJ_TIMEZONE` 設定（預設 `Asia/Taipei`）。
