# 前端技術驗證（任務 2.3）

結論：**Semi Design（`@douyinfe/semi-ui-19`）與 pragmatic-drag-and-drop 採用**，不需更換。

驗證方式：`scripts/e2e.sh spike`（頁面 `/_spike` 只在開發環境顯示）。

| 項目 | 結果 |
|---|---|
| 看板跨欄拖放、插到指定卡片之前 | 通過（`components/DragBoard.tsx`） |
| 5,000 列虛擬樹：只渲染可見列、拖放、收合、捲到底 | 通過（`components/VirtualTree.tsx`） |
| Semi 元件在 React 19 下渲染 | 通過 |

注意事項：

- 虛擬清單的列以 `top` 定位，不用 `transform`。
- Semi 的樣式由各元件自行 import，另需 `_base/base.css`。
- Semi 打包後偏大（含 Table 的區塊約 515 KB，未壓縮），頁面一律按需載入。
- Playwright 使用系統的 `/opt/pw-browsers/chromium`（存在時）。
