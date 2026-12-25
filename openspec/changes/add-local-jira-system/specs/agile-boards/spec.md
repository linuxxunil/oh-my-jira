# Spec Delta

## Purpose

提供 Scrum 與 Kanban 團隊日常使用的看板、backlog、sprint 與版本管理。

## ADDED Requirements

### Requirement: 看板
系統 SHALL 依篩選器建立 Scrum 或 Kanban 看板，支援欄位與狀態對應、泳道、快速篩選與 WIP 上限。

#### Scenario: 拖卡轉換
- **WHEN** 使用者把卡片拖到另一欄
- **THEN** 系統執行對應的 workflow 轉換並套用其規則

#### Scenario: 泳道
- **WHEN** 看板設定依 Epic 或指派人分泳道
- **THEN** 每條泳道橫跨全部欄位並可收合

#### Scenario: 超過 WIP 上限
- **WHEN** 某欄的卡片數超過上限
- **THEN** 該欄以醒目方式標示，但不阻止拖放

### Requirement: Backlog 與 sprint
系統 SHALL 支援 backlog 排序、建立、開始與完成 sprint。

#### Scenario: 完成 sprint
- **WHEN** 完成仍有未完成 issue 的 sprint
- **THEN** 系統要求將其移至 backlog 或其他 sprint

### Requirement: 版本
系統 SHALL 支援建立、發布與封存版本並顯示進度。

#### Scenario: 發布含未完成項目的版本
- **WHEN** 發布仍有未完成 issue 的版本
- **THEN** 系統提示並允許移至其他版本

### Requirement: Burndown
系統 SHALL 為 sprint 提供 burndown 圖。

#### Scenario: 完成 issue
- **WHEN** sprint 中一張有估點的 issue 完成
- **THEN** burndown 的剩餘值下降

#### Scenario: 重新開啟與改估計
- **WHEN** sprint 期間 issue 被重新開啟、改估計或中途加入
- **THEN** burndown 在發生的時間點反映該變動，不改寫更早的數值
