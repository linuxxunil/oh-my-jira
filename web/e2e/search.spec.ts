import { expect, test } from '@playwright/test'
import { api, login, seedProject } from './helpers'

test('中文快速搜尋、JQL、錯誤提示與分享篩選器', async ({ page, browser }) => {
  await seedProject(page, 'SRCH', '搜尋專案')
  await login(page, 'amy', 'amy-pass')
  const config = await api(page, 'GET', '/projects/SRCH/config')
  const task = config.types.find((t: { name: string }) => t.name === 'Task').id
  for (const summary of ['付款流程逾時', '匯出報表格式']) await api(page, 'POST', '/issues', { projectKey: 'SRCH', typeId: task, fields: { summary } })

  await page.getByLabel('快速搜尋').fill('逾時')
  await page.getByLabel('快速搜尋').press('Enter')
  // 索引在數秒內反映
  await expect(async () => {
    await page.getByRole('button', { name: '搜尋', exact: true }).click()
    await expect(page.getByTestId('total')).toHaveText('共 1 筆', { timeout: 500 })
  }).toPass({ timeout: 8000 })
  await expect(page.getByRole('gridcell', { name: '付款流程逾時' })).toBeVisible()

  await page.getByRole('button', { name: '進階搜尋（JQL）' }).click()
  await page.getByLabel('JQL').fill('project = SRCH AND status was 完成')
  await page.getByLabel('JQL').press('Enter')
  await expect(page.getByRole('alert')).toContainText('不支援的查詢語法')

  await page.getByLabel('JQL').fill('project = SRCH ORDER BY key')
  await page.getByLabel('JQL').press('Enter')
  await expect(page.getByTestId('total')).toHaveText('共 2 筆')
  await page.screenshot({ path: '../data/screenshots/search.png' })
  await page.getByRole('button', { name: '儲存篩選器' }).click()
  await page.getByRole('dialog').getByLabel('篩選器名稱').fill('搜尋專案全部')
  await page.getByRole('dialog').locator('.semi-checkbox', { hasText: '分享給所有人' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '儲存' }).click()
  await page.getByRole('button', { name: '收藏 搜尋專案全部' }).click()
  await expect(page.getByRole('button', { name: '收藏 搜尋專案全部' })).toHaveText('★')

  // 批次變更與匯出
  await page.locator('.semi-table-thead .semi-checkbox').click()
  await page.getByRole('button', { name: '批次變更（2）' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('textbox', { name: '附加標籤' }).fill('batch')
  await dialog.getByRole('textbox', { name: '附加標籤' }).press('Enter')
  await dialog.getByRole('button', { name: '套用' }).click()
  await expect(dialog).toContainText('成功 2 張，失敗 0 筆')
  await dialog.getByRole('button', { name: '關閉' }).last().click()
  const download = page.waitForEvent('download')
  await page.getByRole('link', { name: '匯出 CSV' }).click()
  expect((await download).suggestedFilename()).toMatch(/^issues-.*\.csv$/)

  const bob = await browser.newPage()
  await login(bob, 'bob', 'bob-pass')
  await bob.goto('/search')
  await bob.getByRole('button', { name: '搜尋專案全部', exact: true }).click()
  await expect(bob.getByTestId('total')).toHaveText('共 2 筆')
  await bob.close()

})
