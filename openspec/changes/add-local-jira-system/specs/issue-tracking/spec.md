# Spec Delta

## Purpose

提供日常使用 Jira 所需的專案與 issue 管理能力，包含欄位、協作內容、歷史與通知。

## ADDED Requirements

### Requirement: 專案與 issue 類型
系統 SHALL 支援多專案，每個專案有自己的 issue 類型（含子任務類型）、元件與版本。

#### Scenario: 建立子任務
- **WHEN** 使用者在某 issue 下建立子任務
- **THEN** 子任務屬於同一專案並顯示於父 issue

### Requirement: 欄位與畫面
系統 SHALL 支援系統欄位與自訂欄位（文字、數字、日期、單選、多選、串接選單、使用者、標籤、版本），並依專案與 issue 類型決定建立、編輯與檢視畫面的欄位及必填。

#### Scenario: 缺少必填欄位
- **WHEN** 使用者建立 issue 時未填必填欄位
- **THEN** 系統拒絕建立並指出欄位

### Requirement: 不支援的欄位類型
遇到無法對應的總部自訂欄位類型時，系統 SHALL 保留原始值並以唯讀顯示。

#### Scenario: 第三方外掛欄位
- **WHEN** 匯入的 issue 含未支援的外掛欄位
- **THEN** 畫面唯讀顯示其值，同步時不改寫該欄位

### Requirement: Issue 編號與別名
本地新建的 issue SHALL 取得可明顯辨識的暫時編號。取得總部 key 後 MUST 改用總部 key，原暫時編號 MUST 持續可查詢與開啟。

#### Scenario: 開啟舊的暫時編號連結
- **WHEN** 已同步的 issue 被以原暫時編號開啟
- **THEN** 系統顯示同一張 issue 及其正式 key

### Requirement: 協作內容
系統 SHALL 支援留言、@提及、附件、工時紀錄與估計、issue 連結、遠端連結、關注與投票。

#### Scenario: 提及使用者
- **WHEN** 留言中提及某位有瀏覽權限的使用者
- **THEN** 該使用者收到通知

### Requirement: 變更歷史
系統 SHALL 記錄每次欄位、狀態、連結與附件變更的操作者、時間與前後值。

#### Scenario: 檢視歷史
- **WHEN** 使用者修改指派人後開啟歷史
- **THEN** 看到舊值、新值、操作者與時間

### Requirement: 批次變更
系統 SHALL 允許對搜尋結果批次編輯、轉換狀態，並逐筆回報失敗原因。

#### Scenario: 部分失敗
- **WHEN** 批次轉換中有 issue 不符合驗證
- **THEN** 其餘照常轉換，失敗者列出原因

### Requirement: 通知
系統 SHALL 依事件以站內訊息與電子郵件通知回報人、指派人、關注者與被提及者，並允許使用者調整偏好。

#### Scenario: 被指派
- **WHEN** issue 指派給某使用者
- **THEN** 該使用者收到通知

#### Scenario: 郵件伺服器暫時故障
- **WHEN** 寄送通知郵件失敗
- **THEN** 系統稍後重試，使用者的原操作不受影響

### Requirement: Issue 不可刪除
系統 MUST NOT 允許任何使用者（含系統管理員）刪除 issue；不需要的 issue 以結案加 resolution 處理。

#### Scenario: 管理員嘗試刪除
- **WHEN** 系統管理員要求刪除一張 issue
- **THEN** 系統拒絕

### Requirement: 作廢未回寫的 issue
建立者或專案負責人 SHALL 能把尚未回寫總部的本地 issue 標記為「作廢、不回寫」，該 issue 仍保留於本地。

#### Scenario: 作廢誤建的 issue
- **WHEN** 建立者在回寫前將 issue 標記作廢
- **THEN** 同步不在總部建立它，本地仍可查閱

#### Scenario: 已回寫的 issue
- **WHEN** 使用者嘗試作廢已有總部 key 的 issue
- **THEN** 系統拒絕並提示改用結案

### Requirement: 附屬內容刪除
系統 SHALL 允許本人或具刪除權限者刪除留言、附件、工時與連結，並記錄於歷史。

#### Scenario: 刪除自己的留言
- **WHEN** 使用者刪除自己的留言
- **THEN** 本地移除該留言並留下刪除紀錄

### Requirement: Wiki markup 文字格式
描述、留言與多行文字欄位 SHALL 以 Jira wiki markup 原文保存與編輯並提供預覽；系統 MUST NOT 在保存或同步時改寫使用者未修改的內容。

#### Scenario: 含表格與程式碼區塊的描述
- **WHEN** 匯入一則含表格、`{code}` 與提及的描述，使用者未修改即再次同步
- **THEN** 本地與總部的原文逐字相同，同步不產生差異

#### Scenario: 提及
- **WHEN** 使用者在留言中以 `[~帳號]` 提及他人
- **THEN** 預覽顯示該使用者名稱，且該使用者收到通知

### Requirement: 匯入與同步不觸發通知
由匯入或自總部拉回造成的變更 MUST NOT 發送本地通知；變更歷史 SHALL 標示來源為使用者、匯入或同步。

#### Scenario: 匯入大量 issue
- **WHEN** 匯入的 issue 指派給某使用者且有關注者
- **THEN** 不寄出任何通知，歷史標示來源為匯入


### Requirement: 同時編輯
兩位使用者編輯同一張 issue 時，系統 MUST NOT 讓較晚儲存者在不知情下覆蓋同一欄位的他人修改。

#### Scenario: 同一欄位被他人先改
- **WHEN** 使用者儲存的欄位在其開啟編輯後已被他人修改
- **THEN** 系統拒絕覆蓋並顯示目前值供使用者決定

#### Scenario: 修改不同欄位
- **WHEN** 兩位使用者先後儲存不同欄位
- **THEN** 兩項修改都保留
