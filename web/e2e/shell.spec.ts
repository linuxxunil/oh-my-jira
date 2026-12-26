import { expect, test } from '@playwright/test'
import { admin, login, pick } from './helpers'

test('導覽、側邊欄、語言切換、環境標示與快捷鍵', async ({ page }) => {
  await admin(page)
  await expect(page.locator('.env-bar')).toHaveText('開發環境')
  await expect(page.locator('.sidebar')).toContainText('專案')

  await page.getByRole('button', { name: '切換語言' }).click()
  await expect(page.locator('.env-bar')).toHaveText('Development')
  await expect(page.locator('.topnav')).toContainText('Projects')
  await page.reload()
  await expect(page.locator('.topnav')).toContainText('Projects')
  await page.getByRole('button', { name: 'Switch language' }).click()
  await expect(page.locator('.topnav')).toContainText('專案')

  await page.locator('body').press('?')
  await expect(page.getByRole('dialog')).toContainText('鍵盤快捷鍵')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toBeHidden()
  await page.locator('body').press('/')
  await expect(page.getByLabel('快速搜尋')).toBeFocused()
  // 在輸入框中按鍵不觸發快捷鍵
  await page.getByLabel('快速搜尋').press('c')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.getByLabel('快速搜尋').blur()
  await page.locator('body').press('c')
  await expect(page.getByRole('dialog')).toContainText('建立')
})

test('管理員新增成員後，該使用者可瀏覽專案', async ({ page, browser }) => {
  const other = await browser.newPage()
  await login(other, 'bob', 'bob-pass')
  await expect(other.getByRole('heading', { name: '專案' })).toBeVisible()
  await expect(other.getByRole('cell', { name: '成員測試' })).toHaveCount(0)

  await admin(page)
  await page.getByRole('button', { name: '新增專案' }).click()
  await page.getByLabel('專案代碼').fill('MEM')
  await page.getByRole('dialog').getByLabel('名稱').fill('成員測試')
  await page.getByRole('dialog').getByRole('button', { name: '建立' }).click()
  await page.getByRole('cell', { name: '成員測試' }).getByRole('link').click()
  await page.locator('.sidebar').getByRole('link', { name: '成員' }).click()
  await pick(page, 'member-user', '王大明')
  await page.getByRole('button', { name: '新增', exact: true }).click()
  await expect(page.locator('table.grid')).toContainText('王大明')

  await page.getByRole('link', { name: '管理' }).click()
  await page.getByLabel('群組名稱').fill('研發部')
  await page.getByRole('button', { name: '新增群組' }).click()
  await pick(page, 'group-add-研發部', '王大明')
  await expect(page.locator('[data-group="研發部"] .chip')).toContainText('王大明')

  await other.reload()
  await expect(other.getByRole('cell', { name: '成員測試' })).toBeVisible()
  await other.close()
})
