# 登入、帳號與權限

規格：`openspec/changes/add-local-jira-system/specs/user-access`。

## 帳號類型

| 類型 | 登入方式 | 用途 |
|---|---|---|
| ldap | 公司 AD 帳號密碼（系統不保存） | 一般使用者 |
| local | 本系統保存的 bcrypt 密碼 | AD 故障時的備援管理員 |
| placeholder | 不能登入 | 匯入資料中尚無帳號的人 |

建立（或重設）備援管理員：`docker compose exec -T api /usr/local/bin/api create-admin rescue`，在提示後輸入 12～72 位元組的密碼。系統拒絕停用最後一個本地管理員。

- 同一帳號 5 分鐘內密碼錯 5 次會暫時鎖定（記在 API 行程記憶體，重啟後清除）。
- 工作階段 12 小時，cookie 為 HttpOnly、SameSite=Lax；寫入請求必須帶 `X-OHJ` 標頭。
- 正式環境必須走 HTTPS 並維持 `OHJ_COOKIE_SECURE=true`。

## AD 設定（`.env`）

| 變數 | 說明 |
|---|---|
| `OHJ_LDAP_URL` | 建議 `ldaps://主機:636` |
| `OHJ_LDAP_STARTTLS` | 用 `ldap://` 時設 `true` |
| `OHJ_LDAP_BIND_DN`、`OHJ_LDAP_BIND_PASSWORD` | 唯讀查詢帳號 |
| `OHJ_LDAP_BASE_DN` | 使用者搜尋起點 |
| `OHJ_LDAP_USER_FILTER` | 選填，含一個 `%s`，預設 `(&(objectClass=user)(sAMAccountName=%s))` |
| `OHJ_LDAP_LOGIN_ATTR` | 選填，預設 `sAMAccountName` |

未加密的 `ldap://` 會被拒絕；只有測試可用 `OHJ_LDAP_ALLOW_PLAINTEXT=true`。
限定群組登入時，在過濾條件加上 `(memberOf=CN=…)`。

## 對應總部使用者

1. 首次以公司帳號登入時，若有同名（AD 帳號 = 總部名稱）的佔位帳號，直接啟用它。
2. 否則建立新帳號，總部名稱預設等於 AD 帳號名稱（已被他人使用則留空）。
3. 名稱對不上時，管理員指定對應：目標屬於佔位帳號時，登入身分、群組與角色併入佔位帳號；屬於其他真實帳號時拒絕。

## 權限

權限授予群組或個別使用者在某專案的角色；系統管理員擁有全部權限。預設角色：管理者（全部）、成員（瀏覽、建立、編輯、轉換、指派）、檢視者（瀏覽）。
新建或匯入的專案沒有任何成員，只有系統管理員看得到。沒有瀏覽權限時一律回 404。

## 總部權杖

- 使用者登錄的 PAT 以 worker 公鑰加密；API 沒有私鑰、無法解密，若 API 環境中出現 `OHJ_TOKEN_PRIVATE_KEY` 會拒絕啟動。
- 產生金鑰：`docker compose run --rm api /usr/local/bin/api keys`。私鑰遺失時所有權杖需重新登錄；私鑰請與資料庫備份分開保存。
- 每次解密寫入 `hq_token_access_log`。
- 到期前 14 天寄信給本人與 `OHJ_OPS_EMAIL`；服務權杖到期日由 `OHJ_HQ_SERVICE_TOKEN_EXPIRES` 指定。
- worker 每小時重新驗證，總部拒絕即標示失效並通知。
