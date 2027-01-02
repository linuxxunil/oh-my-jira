import { expect, test, type Page } from '@playwright/test'
import { admin, api, seedProject } from './helpers'

const column = (page: Page, index: number) => page.locator(`[data-column="${index}"] .card-summary`)

test('Scrum：backlog 排序、建立並開始 sprint、拖卡轉換、WIP、完成 sprint、發布版本', async ({ page }) => {
  await seedProject(page, 'AGL', '敏捷專案')
  await admin(page)
  const config = await api(page, 'GET', '/projects/AGL/config')
  const task = config.types.find((t: { name: string }) => t.name === 'Task').id
  const version = await api(page, 'POST', '/projects/AGL/versions', { name: '2.0' })
  for (const summary of ['甲任務', '乙任務', '丙任務']) await api(page, 'POST', '/issues', { projectKey: 'AGL', typeId: task, fields: { summary, fixVersionIds: [version.id] } })

  await page.getByRole('link', { name: '看板', exact: true }).click()
  await page.getByRole('button', { name: '建立看板' }).click()
  await page.getByRole('dialog').getByLabel('看板名稱').fill('團隊看板')
  await page.getByRole('dialog').locator('.semi-select').nth(1).click()
  await page.getByRole('option', { name: '敏捷專案' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '新增' }).click()

  await expect(page).toHaveURL(/\/boards\/\d+$/)
  const backlog = page.locator('[data-column="backlog"] .card-summary')
  // 索引在數秒內反映
  await expect(async () => {
    await page.reload()
    await expect(backlog).toHaveText(['甲任務', '乙任務', '丙任務'], { timeout: 1000 })
  }).toPass({ timeout: 10_000 })

  const card = (summary: string) => page.locator('[data-card]').filter({ hasText: summary })
  await card('丙任務').dragTo(card('甲任務'), { targetPosition: { x: 40, y: 3 } })
  await expect(backlog).toHaveText(['丙任務', '甲任務', '乙任務'])

  await page.getByRole('button', { name: '建立 Sprint' }).click()
  const sprint = page.locator('[data-column^="s"]')
  await expect(sprint).toContainText('AGL Sprint 1')
  await card('丙任務').dragTo(sprint)
  await expect(sprint.locator('.card-summary')).toHaveText(['丙任務'])
  await card('甲任務').dragTo(sprint)
  await expect(sprint.locator('.card-summary')).toHaveText(['丙任務', '甲任務'])
  await page.getByRole('button', { name: '開始 Sprint' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '開始 Sprint' }).click()
  await expect(sprint).toContainText('進行中')

  // WIP 上限：超過只標示、不阻擋
  await page.getByRole('button', { name: '看板設定' }).click()
  await page.getByTestId('column-setting-1').getByRole('spinbutton').fill('1')
  await page.getByRole('dialog').getByRole('button', { name: '儲存' }).click()
  await page.getByRole('tab', { name: '看板' }).click()
  await expect(column(page, 0)).toHaveText(['丙任務', '甲任務'])
  await card('丙任務').dragTo(page.locator('[data-column="1"]'))
  await expect(column(page, 1)).toHaveText(['丙任務'])
  await card('甲任務').dragTo(page.locator('[data-column="1"]'))
  await expect(column(page, 1)).toHaveCount(2)
  await expect(page.locator('[data-column="1"]')).toContainText('超過上限')
  await page.screenshot({ path: '../data/screenshots/board.png' })

  // 拖到完成欄：有畫面的轉換先開對話框
  await card('丙任務').dragTo(page.locator('[data-column="2"]'))
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('AGL-L3')
  await dialog.getByRole('button', { name: '完成', exact: true }).click()
  await expect(column(page, 2)).toHaveText(['丙任務'])

  await page.getByRole('tab', { name: 'Backlog' }).click()
  await page.getByRole('button', { name: '完成 Sprint' }).click()
  await expect(page.getByRole('dialog')).toContainText('未完成的議題：1 張')
  await page.getByRole('dialog').getByRole('button', { name: '完成 Sprint' }).click()
  await expect(backlog).toHaveText(['甲任務', '乙任務'])

  await page.goto('/projects/AGL/versions')
  await expect(page.getByRole('row').filter({ hasText: '2.0' })).toContainText('1 / 3')
  await page.getByRole('button', { name: '發布', exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('還有 2 張未完成')
  await page.getByRole('dialog').getByRole('button', { name: '發布' }).click()
  await expect(page.getByRole('row').filter({ hasText: '2.0' })).toContainText('已發布')
})

test('泳道可收合、快速篩選、burndown', async ({ page }) => {
  await seedProject(page, 'BRN', '燃盡專案')
  await admin(page)
  const config = await api(page, 'GET', '/projects/BRN/config')
  const type = (name: string) => config.types.find((t: { name: string }) => t.name === name).id
  const create = (typeName: string, fields: object) => api(page, 'POST', '/issues', { projectKey: 'BRN', typeId: type(typeName), fields })
  const board = await api(page, 'POST', '/boards', { name: '燃盡看板', type: 'scrum', projectKey: 'BRN' })
  const sprint = await api(page, 'POST', `/boards/${board.id}/sprints`, {})
  const epic = await create('Epic', { summary: '金流' })
  const a = await create('Story', { summary: '付款頁', epicId: epic.id, originalEstimate: 28800 })
  const b = await create('Story', { summary: '無史詩的事', originalEstimate: 14400 })
  for (const issue of [a, b]) await api(page, 'PUT', `/issues/${issue.key}/schedule`, { sprint: sprint.id })
  await api(page, 'POST', `/sprints/${sprint.id}/start`, { endAt: new Date(Date.now() + 7 * 86_400_000).toISOString() })
  await api(page, 'POST', `/issues/${a.key}/transitions`, { transitionId: 'done', fields: {} })
  await api(page, 'PUT', `/boards/${board.id}`, {
    name: '燃盡看板', swimlane: 'epic', quickFilters: [{ name: '未完成', jql: 'resolution is EMPTY' }],
    columns: [{ name: '做', statusIds: [1, 2] }, { name: '完', statusIds: [3] }],
  })
  await page.goto(`/boards/${board.id}`)
  const lanes = page.getByTestId('lane')
  await expect(async () => {
    await page.reload()
    await expect(lanes).toHaveCount(2, { timeout: 1000 })
  }).toPass({ timeout: 10_000 })
  await expect(lanes.first()).toContainText('金流')
  await expect(lanes.last()).toContainText('未指定')
  await page.screenshot({ path: '../data/screenshots/swimlanes.png' })
  await lanes.first().getByRole('button', { name: '金流' }).click()
  await expect(lanes.first().locator('.card-summary')).toHaveCount(0)
  await page.getByRole('button', { name: '未完成', exact: true }).click()
  await expect(lanes).toHaveCount(1)

  await page.getByRole('tab', { name: 'Burndown' }).click()
  const chart = page.getByRole('img', { name: 'Burndown 圖' })
  await chart.hover({ position: { x: 100, y: 100 } })
  await expect(page.locator('.chart-tip')).toBeVisible()
  await page.getByText('資料表').click()
  await expect(page.locator('details tbody tr')).toHaveCount(2)
  await page.screenshot({ path: '../data/screenshots/burndown.png' })
})
