# Spec Delta

## Purpose

讓本地的狀態流轉行為比照總部 Jira，並在無法取得總部完整定義時提供可檢核的重建方式。

## ADDED Requirements

### Requirement: 狀態與轉換
系統 SHALL 支援狀態（含 To Do／In Progress／Done 分類）、單向轉換、全域轉換、起始轉換與獨立的 resolution。

#### Scenario: 只顯示合法轉換
- **WHEN** 使用者開啟某狀態的 issue
- **THEN** 只看到從該狀態出發且自己符合條件的轉換

### Requirement: 轉換規則
每個轉換 SHALL 可設定條件（可用 all／any 巢狀組合）、轉換畫面、驗證器與後置動作。

#### Scenario: 驗證失敗
- **WHEN** 轉換的驗證器不通過
- **THEN** 狀態不變，後置動作不執行，使用者看到原因

#### Scenario: 設定 resolution
- **WHEN** 進入完成狀態的轉換設有設定 resolution 的後置動作
- **THEN** issue 的 resolution 隨轉換一併寫入

### Requirement: Workflow 對應
系統 SHALL 依專案與 issue 類型對應 workflow。

#### Scenario: 不同類型不同流程
- **WHEN** 同專案的 Bug 與 Task 對應不同 workflow
- **THEN** 兩者提供各自的轉換

### Requirement: 草稿與發布
修改使用中的 workflow SHALL 先形成草稿，發布時若有 issue 位於被移除的狀態，MUST 要求指定遷移目標。

#### Scenario: 移除使用中的狀態
- **WHEN** 管理員發布移除了仍有 issue 的狀態
- **THEN** 系統要求指定目標狀態後才發布

### Requirement: 從總部重建 workflow
系統 SHALL 依總部可讀取的狀態清單、issue 可用轉換與變更歷史產生 workflow 草稿，並逐一標示每個轉換的證據來源。

#### Scenario: 涵蓋缺口
- **WHEN** 某狀態沒有可取樣的 issue
- **THEN** 草稿將該狀態標示為「轉換未驗證」

### Requirement: 重建結果需人工確認
重建的 workflow MUST 經管理員確認後才能啟用；條件、驗證器與後置動作由管理員手動設定。

#### Scenario: 啟用未確認草稿
- **WHEN** 草稿仍有未處理的未驗證項目
- **THEN** 系統列出項目，要求逐一確認後才啟用

### Requirement: 與總部轉換對照
系統 SHALL 保存本地狀態與轉換對總部狀態與轉換的對照，供同步使用。

#### Scenario: 本地新增的狀態
- **WHEN** 某狀態沒有總部對照
- **THEN** 管理畫面警告位於該狀態的 issue 無法回寫狀態
