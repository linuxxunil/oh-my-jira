# 總部 Jira 唯讀探測

對應 `add-local-jira-system` 任務 1.1、1.2（讀取）與 1.4（寫入）。

**`hq-reports/` 已列入 `.gitignore`：本版本庫是公開的，報告只能人工檢查後貼回對話，不要提交。**只發送 GET，不修改總部任何資料。只需 Python 3。

## 執行

在儲存庫根目錄：

```bash
read -rs JIRA_TOKEN && export JIRA_TOKEN   # 貼上權杖後按 Enter，不會顯示也不進 shell 歷史
export JIRA_BASE_URL=https://你的總部網址
export JIRA_PROJECTS=KEY1,KEY2              # 試點專案，1～2 個
python3 scripts/hq-probe/probe.py
unset JIRA_TOKEN
```

報告寫到 `hq-reports/hq-api-findings.md`。

- 每個請求間隔 0.5 秒（`--delay` 可調）。每個專案有一次要求最多 1000 筆 issue 的搜尋，建議離峰執行。
- 不跟隨轉址；非 HTTPS 需明確加 `--allow-http`。
- 報告以 P1、P2 代稱專案，字串值遮蔽；保留版本號、欄位型別代碼、Structure 項目類型代碼與各類筆數。**提交前請人工看過一次。**

## wiki 渲染對照樣本（任務 3.3）

```bash
python3 scripts/hq-probe/probe.py --samples        # 與上面相同的環境變數
go test ./internal/wiki/ -run TestAgainstHQ      # 讀取樣本並比對
```

- 樣本寫到 `hq-reports/wiki-samples/`（每個專案最多 100 個，`--sample-limit` 可調），來源是描述與留言。
- 樣本是**未去識別化的實際內容**：已列入 `.gitignore`，只留在執行的主機上，比對完請刪除。
- 有安全層級的 issue 與限制可見度的留言不取樣。

## 寫入實測（任務 1.2 後半、1.3）

`write_probe.py` 會在總部**建立資料**，不加 `--yes` 只列出計畫。

```bash
read -rs JIRA_TOKEN && export JIRA_TOKEN
export JIRA_BASE_URL=https://你的總部網址
export JIRA_TEST_PROJECT=總部核准的測試專案KEY
python3 scripts/hq-probe/write_probe.py --structure --writes          # 先看計畫
python3 scripts/hq-probe/write_probe.py --structure --writes --yes    # 真的執行
unset JIRA_TOKEN
```

- `--structure`：自建一個測試 structure（名稱以「[oh-my-jira 探測]」開頭），加入、移除一個 issue 節點後刪除，報告最後寫出 design D10 的結論。
- `--writes`：在測試專案建立 2～4 張 issue，測試建立後能否用唯一標記搜尋找回、修改、`notifyUsers=false`、留言、附件、工時、連結、遠端連結、Epic Link、子任務與一個不需填欄位的轉換。
- 總部 issue 不刪除，一律加標籤 `ohj-probe`，事後可用 `labels = ohj-probe` 找到並關閉。
- 報告寫到 `hq-reports/hq-api-findings-write.md`，專案 key 以 T1 代稱、錯誤只記欄位名稱；通知信是否寄出需由收件人填入報告中的表格。

## 測試

```bash
python3 -m unittest discover -s scripts/hq-probe
```
