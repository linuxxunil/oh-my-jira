# Spec Delta

## Purpose

在沒有管理員權限的情況下，把總部 Jira 中可讀取的資料完整且可查核地複製到本系統。

## ADDED Requirements

### Requirement: 以權杖連線
系統 SHALL 以個人存取權杖連線總部，並提供連線與權限檢查結果。

#### Scenario: 權杖失效
- **WHEN** 權杖過期或被撤銷
- **THEN** 系統停止該次作業並通知管理員，不標記任何資料為刪除

### Requirement: 選擇匯入範圍
管理員 SHALL 能選擇要匯入的專案或 JQL 範圍；預設範圍為全部未結案 issue 加上最近 2 年有更新的已結案 issue。只匯入成員全在本系統作業的專案。

#### Scenario: 預覽
- **WHEN** 管理員設定範圍
- **THEN** 系統先顯示 issue 數量與附件大小估計

### Requirement: 匯入內容
在匯入範圍內，匯入 SHALL 包含中繼資料、issue 欄位、留言、附件、工時、連結、子任務、sprint、版本、元件與可讀取的變更歷史，並保留原始作者與時間。

#### Scenario: 匯入既有 issue
- **WHEN** 匯入完成
- **THEN** issue 沿用總部 key，留言顯示總部原作者與時間

### Requirement: 匯入 Structure
當 token 可讀取總部 Structure 時，系統 SHALL 匯入 structure 的階層與順序；無法重現的動態部分以匯入當下的靜態節點呈現並標示。

#### Scenario: 無法讀取 Structure
- **WHEN** 總部拒絕以權杖讀取 Structure
- **THEN** 其他資料照常匯入，報告指出 Structure 未匯入

### Requirement: 可續傳與可重複
匯入中斷後 SHALL 能從中斷處續傳，重複匯入 MUST NOT 產生重複資料。

#### Scenario: 中途斷線
- **WHEN** 匯入中斷後重新啟動
- **THEN** 已完成部分不重做，最終筆數無重複

### Requirement: 完整性報告
每次匯入 SHALL 產出報告，列出各類資料的成功、略過與失敗筆數及原因。

#### Scenario: 部分附件下載失敗
- **WHEN** 有附件無法下載
- **THEN** 報告列出對應 issue，且可單獨重試

### Requirement: 限制總部負載
系統 SHALL 允許設定對總部的併發數、請求速率與執行時段。

#### Scenario: 總部回應限流
- **WHEN** 總部回應請求過多或服務不可用
- **THEN** 系統退避重試

### Requirement: 不匯入受限內容
帶有 issue 安全層級或可見度限制的 issue、留言與工時 MUST NOT 匯入，完整性報告 SHALL 列出略過筆數。

#### Scenario: 受限留言
- **WHEN** 匯入範圍內有一則總部限定某角色可見的留言
- **THEN** 本地不保存其內容，報告的受限略過數增加

### Requirement: 建立唯讀參照
匯入 SHALL 為範圍外的父層與連結對象建立唯讀參照，只保存 key、摘要、狀態與類型；受限對象只保存 key。參照的對象在之後的匯入中進入範圍時 MUST 轉為完整 issue，不產生重複。

#### Scenario: 範圍擴大
- **WHEN** 之後的匯入把某唯讀參照的 issue 納入範圍
- **THEN** 該參照轉為完整 issue，既有的父子關係與樹中位置不變


### Requirement: 匯入為唯讀
匯入 MUST NOT 修改總部的任何資料。

#### Scenario: 執行匯入
- **WHEN** 管理員執行預覽或匯入
- **THEN** 系統只向總部發出讀取請求
