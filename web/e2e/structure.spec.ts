import { execFileSync } from 'node:child_process'
import { expect, test, type Page } from '@playwright/test'
import { api, login, seedProject } from './helpers'

const outline = (page: Page) =>
  page.locator('[data-row]').evaluateAll((rows) =>
    rows.map((r) => '-'.repeat(Number(r.getAttribute('data-depth'))) + (r.querySelector('.tree-cell .cell, .tree-cell strong')?.textContent ?? '')).join(' '))

test('建立結構：展開、鍵盤縮排、拖放改 Epic Link、就地編輯、復原', async ({ page }) => {
  await seedProject(page, 'TREE', '結構專案')
  await login(page, 'amy', 'amy-pass')
  const config = await api(page, 'GET', '/projects/TREE/config')
  const type = (name: string) => config.types.find((t: { name: string }) => t.name === name).id
  const create = (typeName: string, fields: object) => api(page, 'POST', '/issues', { projectKey: 'TREE', typeId: type(typeName), fields })
  const epicA = await create('Epic', { summary: '史詩甲' })
  const epicB = await create('Epic', { summary: '史詩乙' })
  await create('Story', { summary: '故事', epicId: epicA.id, remainingEstimate: 7200 })

  await page.getByRole('link', { name: '結構', exact: true }).click()
  await page.getByRole('button', { name: '建立結構' }).click()
  await page.getByRole('dialog').getByLabel('結構名稱').fill('發布計畫')
  await page.getByRole('dialog').getByRole('button', { name: '新增' }).click()
  await expect(page.getByRole('heading', { name: '發布計畫' })).toBeVisible()

  for (const epic of [epicA, epicB]) {
    await page.getByRole('button', { name: '加入議題' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.locator('.semi-select').click()
    await page.locator('.semi-select input').last().fill(epic.key)
    await page.getByRole('option', { name: new RegExp(epic.key) }).click()
    await dialog.getByRole('button', { name: '新增' }).click()
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(page.getByRole('row').filter({ hasText: epic.summary })).toBeVisible()
  }
  await page.getByRole('button', { name: '產生器' }).click()
  await page.getByRole('menuitem', { name: '展開（關係）' }).click()
  await page.getByRole('dialog').getByRole('button', { name: '儲存' }).click()
  await expect.poll(() => outline(page)).toBe('史詩甲 -故事 史詩乙')
  await expect(page.getByRole('row').filter({ hasText: '史詩甲' })).toContainText('2h')

  // 拖放展開出來的列：改的是 Epic Link
  const story = page.getByRole('row').filter({ hasText: '故事' })
  await story.dragTo(page.getByRole('row').filter({ hasText: '史詩乙' }), { targetPosition: { x: 300, y: 16 } })
  await expect.poll(() => outline(page)).toBe('史詩甲 史詩乙 -故事')

  // 就地編輯
  await story.getByText('故事', { exact: true }).dblclick()
  await page.getByLabel('摘要').fill('故事（改）')
  await page.getByLabel('摘要').press('Enter')
  await expect.poll(() => outline(page)).toBe('史詩甲 史詩乙 -故事（改）')

  // 鍵盤：凸排手動節點回到上層、縮排、上下移
  await page.getByRole('row').filter({ hasText: '史詩乙' }).click({ position: { x: 300, y: 16 } })
  await page.getByRole('treegrid').press('Alt+ArrowUp')
  await expect.poll(() => outline(page)).toBe('史詩乙 -故事（改） 史詩甲')
  await page.getByRole('treegrid').press('Alt+ArrowDown')
  await expect.poll(() => outline(page)).toBe('史詩甲 史詩乙 -故事（改）')
  await page.getByRole('treegrid').press('Alt+ArrowRight')
  await expect.poll(() => outline(page)).toBe('史詩甲 -史詩乙 --故事（改）')
  await page.getByRole('button', { name: '復原' }).click()
  await expect.poll(() => outline(page)).toBe('史詩甲 史詩乙 -故事（改）')
  await page.screenshot({ path: '../data/screenshots/structure.png' })
})

test('5,000 個節點：虛擬捲動、收合與拖放', async ({ page }) => {
  await seedProject(page, 'BIG', '大型專案')
  await login(page, 'amy', 'amy-pass')
  const { id } = await api(page, 'POST', '/structures', { name: '大樹' })
  // 100 個資料夾、各 49 張議題，直接寫入資料庫
  execFileSync('psql', [process.env.OHJ_DATABASE_URL!, '-qv', 'ON_ERROR_STOP=1', '-c', `
    INSERT INTO issues (project_id, type_id, key, summary, status_id)
      SELECT p.id, t.id, 'BIG-L' || g, '大量節點 ' || g, 1 FROM projects p JOIN issue_types t ON t.project_id=p.id AND t.name='Task', generate_series(1,4900) g WHERE p.key='BIG';
    INSERT INTO structure_nodes (structure_id, position, kind, title) SELECT ${id}, 'a' || lpad(f::text, 4, '0') || 'V', 'folder', '資料夾 ' || f FROM generate_series(1,100) f;
    INSERT INTO structure_nodes (structure_id, parent_id, position, kind, issue_id)
      SELECT ${id}, n.id, 'a' || lpad(x.k::text, 4, '0') || 'V', 'issue', x.id
      FROM (SELECT id, ((row_number() OVER (ORDER BY id) - 1) / 49 + 1) AS f, row_number() OVER (ORDER BY id) AS k FROM issues WHERE key LIKE 'BIG-%') x
      JOIN structure_nodes n ON n.structure_id=${id} AND n.title = '資料夾 ' || x.f;`])

  const started = Date.now()
  await page.goto(`/structures/${id}`)
  await expect(page.getByTestId('row-count')).toHaveText('5000 列')
  await expect(page.getByRole('row').filter({ hasText: '大量節點 1' }).first()).toBeVisible()
  const elapsed = Date.now() - started
  console.log(`5000 節點載入 ${elapsed}ms`)
  expect(elapsed).toBeLessThan(5000)
  expect(await page.locator('[data-row]').count()).toBeLessThan(80)

  const rows = page.locator('[data-row]')
  const folder = page.getByRole('row').filter({ hasText: '資料夾 1' }).first()
  await folder.locator('.tree-toggle').click()
  await expect(rows.nth(1)).toContainText('資料夾 2')

  // 把資料夾 2 拖到資料夾 1 之前，整棵子樹一起移動
  await rows.nth(1).dragTo(rows.nth(0), { targetPosition: { x: 300, y: 3 } })
  await expect(rows.first()).toContainText('資料夾 2', { timeout: 10_000 })
  await expect(rows.nth(1)).toContainText('大量節點 50')

  await page.getByRole('treegrid').evaluate((el) => (el.scrollTop = el.scrollHeight))
  await expect(page.getByRole('row').filter({ hasText: '大量節點 4900' })).toBeVisible()
})
