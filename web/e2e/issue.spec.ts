import { expect, test } from '@playwright/test'
import { api, login, seedProject } from './helpers'

test('建立 issue、編輯、指派、留言到歷史', async ({ page, browser }) => {
  await seedProject(page, 'DEMO', '示範專案')
  await login(page, 'amy', 'amy-pass')
  await page.goto('/projects/DEMO')
  await page.locator('body').press('c')
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('摘要').fill('登入頁在小螢幕上版面跑掉')
  await dialog.getByLabel('描述').fill('h3. 重現步驟\n# 開啟登入頁\n# 縮小視窗\n\n||瀏覽器||結果||\n|Edge|*跑版*|')
  await dialog.getByRole('button', { name: '預覽' }).click()
  await expect(dialog.locator('.wiki th').first()).toHaveText('瀏覽器')
  await dialog.getByRole('button', { name: '建立' }).click()
  await expect(page).toHaveURL(/browse\/DEMO-L1$/)
  await expect(page.locator('h2')).toHaveText('登入頁在小螢幕上版面跑掉')
  await expect(page.getByText('暫時編號')).toBeVisible()
  await expect(page.locator('.wiki li').first()).toHaveText('開啟登入頁')

  await page.locator('body').press('i')
  await expect(page.locator('aside.issue-side')).toContainText('林小安')
  await page.locator('body').press('a')
  await expect(page.getByTestId('assign-user')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('assign-user')).toBeHidden()

  await page.locator('body').press('e')
  await page.getByRole('dialog').getByLabel('摘要').fill('登入頁在手機上版面跑掉')
  await page.getByRole('dialog').getByRole('button', { name: '儲存' }).click()
  await expect(page.locator('h2')).toHaveText('登入頁在手機上版面跑掉')

  // 他人先改同一欄位 → 顯示衝突，不會默默覆蓋
  await page.getByRole('button', { name: '編輯', exact: true }).first().click()
  await page.getByRole('dialog').getByLabel('摘要').fill('我的版本')
  const bob = await browser.newPage()
  await login(bob, 'bob', 'bob-pass')
  await api(bob, 'PATCH', '/issues/DEMO-L1', { changes: { summary: '王大明改的版本' } })
  await page.getByRole('dialog').getByRole('button', { name: '儲存' }).click()
  await expect(page.getByRole('dialog').getByRole('alert')).toContainText('王大明改的版本')
  await page.getByRole('dialog').getByRole('button', { name: '取消' }).click()

  await page.locator('body').press('m')
  const comment = page.getByLabel('新增留言', { exact: true }).locator('visible=true').first()
  await expect(comment).toBeFocused()
  await comment.fill('[~bob] 麻煩看一下 {{viewport}} 設定')
  await page.getByRole('button', { name: '新增留言' }).click()
  await expect(page.locator('.comment .mention')).toHaveText('@王大明')

  await page.getByTestId('file-input').setInputFiles({ name: 'log.txt', mimeType: 'text/plain', buffer: Buffer.from('error') })
  await expect(page.getByRole('link', { name: 'log.txt' })).toBeVisible()
  await page.evaluate(() => window.scrollTo(0, 0))
  await page.screenshot({ path: '../data/screenshots/issue.png', fullPage: true })

  await page.getByRole('tab', { name: '歷史' }).click()
  await expect(page.getByRole('tabpanel')).toContainText('登入頁在手機上版面跑掉')

  // 被提及者收到通知
  await bob.goto('/')
  await bob.getByRole('button', { name: '通知' }).click()
  await expect(bob.locator('.notifications')).toContainText('提及了你')
  await bob.close()
})
