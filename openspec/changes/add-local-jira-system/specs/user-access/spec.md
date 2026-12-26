# Spec Delta

## Purpose

控管誰能登入本系統、能看到與修改哪些內容，避免複製到本地的總部資料被未授權者看到。

## ADDED Requirements

### Requirement: 帳號與登入
系統 SHALL 要求使用者登入後才能存取任何資料，並 SHALL 允許管理員停用帳號。

#### Scenario: 未登入存取
- **WHEN** 未登入者開啟任一 issue 連結
- **THEN** 系統導向登入頁，不顯示任何 issue 內容

### Requirement: LDAP／AD 登入
系統 SHALL 支援以公司 LDAP／AD 帳號密碼登入，並 MUST NOT 保存網域密碼。

#### Scenario: AD 停用的帳號
- **WHEN** 在 AD 已停用的使用者嘗試登入
- **THEN** 系統拒絕登入

### Requirement: 本地備援帳號
系統 SHALL 提供本地管理員帳號，在 LDAP／AD 無法連線時仍可登入。

#### Scenario: AD 故障
- **WHEN** AD 無法連線時本地管理員登入
- **THEN** 登入成功，且 AD 使用者看到目錄服務無法使用的訊息

### Requirement: 對應總部使用者
系統 SHALL 以總部使用者名稱對應系統帳號，並允許管理員手動指定對應；匯入資料中尚無帳號的人員 MUST 建立為不可登入的佔位帳號，於啟用或首次 LDAP／AD 登入且對應成功後可使用。

#### Scenario: 匯入到尚未開通的指派人
- **WHEN** 匯入的 issue 指派給尚無系統帳號的人
- **THEN** issue 仍顯示該人姓名，且該帳號在啟用或對應成功前無法登入

### Requirement: 專案角色與權限
系統 SHALL 以群組與專案角色控制瀏覽、建立、編輯、轉換、指派、刪除、管理 sprint、管理專案等權限。

#### Scenario: 無瀏覽權限
- **WHEN** 使用者不具某專案的瀏覽權限
- **THEN** 該專案的 issue 不出現在搜尋、看板、Structure 與連結清單中

### Requirement: 匯入專案預設不公開
新匯入的專案 MUST 預設僅系統管理員可見，直到管理員依專案負責人提供的成員與角色清單設定權限。

#### Scenario: 尚未設定成員
- **WHEN** 一般使用者在成員設定前搜尋新匯入的專案
- **THEN** 看不到任何該專案的內容

### Requirement: 個人總部權杖
使用者 SHALL 能選擇登錄自己的總部存取權杖供同步使用。系統 MUST 加密保存權杖，且任何畫面、API 回應與日誌都 MUST NOT 顯示完整權杖。

#### Scenario: 登錄權杖
- **WHEN** 使用者儲存權杖並回到設定頁
- **THEN** 只看到遮罩後的權杖與驗證結果

### Requirement: 權杖到期與撤銷
系統 SHALL 在個人或服務權杖到期前 14 天通知擁有者與維運負責人；權杖失效時 MUST 停用該權杖的回寫並通知擁有者。

#### Scenario: 權杖即將到期
- **WHEN** 權杖距到期少於 14 天
- **THEN** 擁有者與維運負責人收到提醒
