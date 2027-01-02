import { expect, test } from '@playwright/test'

test('看板可拖放卡片到另一欄與指定位置', async ({ page }) => {
  await page.goto('/_spike')
  const column = (id: string) => page.locator(`[data-column="${id}"] [data-card]`)
  await page.locator('[data-card="A"]').dragTo(page.locator('[data-column="done"]'))
  await expect(column('done')).toHaveText(['A'])
  await page.locator('[data-card="C"]').dragTo(page.locator('[data-card="B"]'), { targetPosition: { x: 20, y: 4 } })
  await expect(column('todo')).toHaveText(['C', 'B'])
})

test('5,000 列虛擬樹只渲染可見列，可捲動、收合與拖放', async ({ page }) => {
  await page.goto('/_spike')
  const rows = page.locator('[data-row]')
  await expect(rows.first()).toBeVisible()
  expect(await rows.count()).toBeLessThan(60)
  await page.locator('[data-row="n2"]').dragTo(page.locator('[data-row="n5"]'), { targetPosition: { x: 50, y: 30 } })
  await expect(rows.nth(5)).toHaveAttribute('data-row', 'n2')
  await page.locator('[data-row="n0"] .tree-toggle').click()
  await expect(page.locator('[data-row="n1"]')).toHaveCount(0)
  await page.locator('.tree').evaluate((el) => (el.scrollTop = el.scrollHeight))
  await expect(page.locator('[data-row="n4999"]')).toBeVisible()
})
