# Spec Delta

## Purpose

提供類似 Structure plugin 的多層父子階層管理，讓使用者以樹狀方式組織、檢視與彙總 issue。

## ADDED Requirements

### Requirement: 原生父子關係
系統 SHALL 支援 Sub-task、Epic Link、Parent Link 與指定類型的 issue link 作為父子關係，並在 issue 畫面顯示父層與子層。

#### Scenario: 設定 Epic
- **WHEN** 使用者把 Story 指到某 Epic
- **THEN** 兩張 issue 的畫面都顯示此關係

### Requirement: 多個 Structure
使用者 SHALL 能建立多個 structure，各自擁有不限固定層級的樹，可包含 issue 與資料夾；同一 issue 可出現在不同 structure。

#### Scenario: 同一 issue 在兩棵樹
- **WHEN** issue 在甲、乙兩個 structure 位於不同父節點
- **THEN** 在甲調整位置不影響乙的手動排列

### Requirement: 樹狀操作
系統 SHALL 支援拖放與鍵盤操作（上下移動、縮排、凸排）、展開收合、就地編輯欄位、在樹中新建 issue。

#### Scenario: 拖放子樹
- **WHEN** 使用者把含子節點的節點拖到另一父節點下
- **THEN** 整個子樹一起移動

#### Scenario: 形成循環
- **WHEN** 使用者把節點拖到自己的子孫下
- **THEN** 系統拒絕操作

### Requirement: 自動產生器
系統 SHALL 提供 insert（依查詢）、extend（依父子關係展開）、group、sort、filter 產生器，作用範圍限於所在節點之下，資料變更後結果隨之更新。

#### Scenario: 新增子任務自動出現
- **WHEN** 某樹以 extend 展開子任務，且有人新增子任務
- **THEN** 該子任務出現在父節點下

### Requirement: 關係連動
對由 extend 產生的節點拖放改變父節點時，系統 SHALL 更新對應的原生關係；手動節點的拖放 MUST NOT 改變原生關係。

#### Scenario: 在 Epic 展開下搬移 Story
- **WHEN** 使用者把自動產生的 Story 拖到另一個 Epic 下
- **THEN** Story 的 Epic Link 改為新的 Epic

### Requirement: 欄位與彙總
系統 SHALL 允許自選欄位並儲存為檢視，支援對子樹彙總（加總、計數、進度、最早與最晚日期）與公式欄位。

#### Scenario: 工時彙總
- **WHEN** 子節點的剩餘工時改變
- **THEN** 所有祖先節點的彙總值更新，同一 issue 在同一子樹只計一次

### Requirement: 分享與歷史
每個 structure SHALL 有檢視、編輯、管理三種權限並保留變更歷史；使用者看不到無權瀏覽的 issue。

#### Scenario: 復原誤刪
- **WHEN** 具編輯權者復原一次移除子樹的操作
- **THEN** 子樹回到原位置

### Requirement: 範圍外的父層與連結
父層或連結對象不在本地時（超出匯入範圍、屬未搬遷專案、或因受限未匯入），系統 SHALL 以唯讀參照呈現，保留父子關係與樹中位置；同步 MUST NOT 改寫這些參照。

#### Scenario: Epic 已結案超過 2 年
- **WHEN** 匯入的 Story 的 Epic 不在匯入範圍
- **THEN** Story 顯示該 Epic 的 key、摘要與狀態並可連回總部，該 Epic 不可在本地編輯

#### Scenario: 受限的父層
- **WHEN** 父層 issue 帶有安全層級
- **THEN** 只顯示「受限，請至總部查看」，不顯示其摘要
