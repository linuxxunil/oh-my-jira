# Spec Delta

## Purpose

讓使用者以熟悉的 Jira 搜尋方式快速找到 issue，並重複使用查詢條件。

## ADDED Requirements

### Requirement: 快速與基本搜尋
系統 SHALL 支援以 key、暫時編號與文字快速搜尋（含中文子字串），以及以欄位條件篩選。

#### Scenario: 中文關鍵字
- **WHEN** 使用者搜尋摘要中的兩個中文字
- **THEN** 結果包含該 issue

### Requirement: JQL 子集
系統 SHALL 支援常用 JQL：AND／OR／NOT、比較、IN、IS EMPTY、文字包含、ORDER BY、currentUser()、相對日期與 sprint／版本函式。

#### Scenario: 不支援的語法
- **WHEN** 查詢使用未支援的運算子或函式
- **THEN** 系統指出不支援的部分，不回傳部分結果

### Requirement: 儲存的篩選器
使用者 SHALL 能儲存、分享與收藏篩選器，並供看板與 structure 產生器使用。

#### Scenario: 分享篩選器
- **WHEN** 使用者將篩選器分享給群組
- **THEN** 群組成員可使用，且只看到自己有權瀏覽的結果

### Requirement: 匯出結果
系統 SHALL 允許將搜尋結果匯出為 CSV。

#### Scenario: 匯出
- **WHEN** 使用者匯出結果
- **THEN** 下載的檔案含所選欄位且僅含有權瀏覽的 issue

### Requirement: 回應時間
在 20 萬張 issue、100 位同時使用者下，常見搜尋、開啟 issue 與看板載入的第 95 百分位回應時間 SHALL 低於 2 秒。

#### Scenario: 負載測試
- **WHEN** 以上述規模執行負載測試
- **THEN** 第 95 百分位低於 2 秒


### Requirement: 搜尋結果的權限與即時性
搜尋、看板與產生器 MUST 依使用者目前的權限過濾結果，已儲存的變更 SHALL 在 5 秒內反映於搜尋結果。

#### Scenario: 權限剛被移除
- **WHEN** 使用者被移出專案後立即搜尋
- **THEN** 結果的內容與總數都不含該專案的 issue

#### Scenario: 剛修改的 issue
- **WHEN** 使用者修改狀態 5 秒後以新狀態搜尋
- **THEN** 結果包含該 issue

### Requirement: 搜尋服務故障
搜尋服務無法使用時，系統 SHALL 仍能以 key 開啟、建立與編輯 issue，並 MUST 明確顯示搜尋暫時無法使用，而非顯示空結果。

#### Scenario: 故障期間編輯
- **WHEN** 搜尋服務停止時使用者修改 issue
- **THEN** 修改成功，且服務恢復後可搜尋到新內容

### Requirement: 重建搜尋資料
管理員 SHALL 能重建搜尋資料而不中斷使用者搜尋，且系統 SHALL 能檢查搜尋資料與正式資料是否一致。

#### Scenario: 線上重建
- **WHEN** 管理員執行重建且期間有 issue 被修改
- **THEN** 重建中搜尋持續可用，完成後包含期間的修改
