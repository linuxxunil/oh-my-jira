// 在已灌資料的負載測試環境上，用瀏覽器量各頁從導覽到內容出現的時間。
// 由 web/ 目錄的 Playwright 執行：node ../scripts/loadtest/pages.mjs
import { createRequire } from 'node:module'
const { chromium } = createRequire(`${process.cwd()}/`)('@playwright/test')

const base = process.env.OHJ_LOAD_URL ?? 'http://127.0.0.1:18090'
const pages = [
  ['首頁', () => '/', (p) => p.getByRole('link', { name: '負載專案 1', exact: true }).first()],
  ['議題頁', () => `/browse/LD${'ABCDEFGHIJ'[Math.floor(Math.random() * 10)]}-${1 + Math.floor(Math.random() * 10000)}`, (p) => p.locator('aside.issue-side')],
  ['搜尋頁', () => '/search', (p) => p.locator('.semi-table-row').first()],
]
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH ?? '/opt/pw-browsers/chromium' })
console.log('| 頁面 | 次數 | p50 | p95 | 最大 |\n|---|---:|---:|---:|---:|')
for (const [name, path, ready] of pages) {
  for (const cached of [false, true]) {
    const times = []
    let context
    for (let i = 0; i < 20; i++) {
      if (!cached || !context) {
        await context?.close()
        context = await browser.newContext({ locale: 'zh-TW' })
        await context.addCookies([{ name: 'ohj_session', value: 'loadtest-2', url: base }])
        if (cached) await (await context.newPage()).goto(base)
      }
      const page = await context.newPage()
      const start = Date.now()
      await page.goto(base + path())
      await ready(page).waitFor()
      times.push(Date.now() - start)
      await page.close()
    }
    await context.close()
    times.sort((a, b) => a - b)
    console.log(`| ${name}（${cached ? '有' : '無'}快取） | ${times.length} | ${times[9]}ms | ${times[18]}ms | ${times[19]}ms |`)
  }
}
await browser.close()
