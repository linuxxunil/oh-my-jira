# Spec Delta

## Purpose

讓熟悉總部 Jira 的使用者不需重新學習即可操作，並以一致的視覺風格與慣用語言呈現。

## ADDED Requirements

### Requirement: 操作介面比照 Jira
系統的版面配置、導覽結構、用詞與常用鍵盤快捷鍵 SHALL 比照總部 Jira Server 9.x。

#### Scenario: 熟悉 Jira 的使用者開啟 issue
- **WHEN** 使用者開啟一張 issue
- **THEN** 標題、操作與轉換按鈕、詳細欄位、描述、附件、活動紀錄與右側人員及日期資訊位於與總部相同的相對位置

#### Scenario: 快捷鍵
- **WHEN** 使用者在非輸入狀態按下 `c`
- **THEN** 開啟建立 issue 視窗

### Requirement: 飛書風格視覺
系統的色彩、字重與圖示樣式 SHALL 參照飛書設計規範並在全站一致，且 MUST NOT 使用飛書或 Atlassian 的名稱、標誌與圖示素材。

#### Scenario: 主要操作
- **WHEN** 使用者在任一頁面看到主要按鈕、連結或選取項目
- **THEN** 它們使用同一個藍色主色

### Requirement: 介面語言
系統 SHALL 提供繁體中文與英文介面，使用者可隨時切換且選擇會保留；同一概念在同一語言中 MUST 使用同一用詞。

#### Scenario: 切換語言
- **WHEN** 使用者把介面切換為英文後重新登入
- **THEN** 導覽、按鈕、系統欄位名稱與錯誤訊息都以英文顯示

#### Scenario: 來自總部的名稱
- **WHEN** 介面語言切換
- **THEN** 狀態、類型、自訂欄位等由總部或管理員定義的名稱維持原文

### Requirement: 環境標示
非正式環境 SHALL 在每個畫面明顯標示環境名稱。

#### Scenario: 開發環境
- **WHEN** 使用者開啟開發環境的任一頁面
- **THEN** 頂部顯示開發環境標示，正式環境則不顯示標示
