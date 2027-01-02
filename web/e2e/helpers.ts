import { expect, type Page } from '@playwright/test'

export async function login(page: Page, username: string, password: string) {
  await page.goto('/')
  await page.getByLabel('帳號').fill(username)
  await page.getByLabel('密碼').fill(password)
  await page.getByRole('button', { name: '登入' }).click()
  await expect(page.getByTestId('user-menu')).toBeVisible()
}

export const admin = (page: Page) => login(page, 'admin', 'admin-password-1')

export async function pick(page: Page, testId: string, search: string) {
  const select = page.getByTestId(testId)
  await select.locator('.semi-select').click()
  await page.locator('.semi-select-option-list-wrapper input, .semi-select input').last().fill(search)
  await page.getByRole('option', { name: new RegExp(search) }).first().click()
}

export async function api(page: Page, method: string, path: string, data?: unknown) {
  const res = await page.request.fetch('/api' + path, { method, data, headers: { 'X-OHJ': '1' } })
  expect(res.ok(), `${method} ${path} ${res.status()}`).toBeTruthy()
  const text = await res.text()
  return text ? JSON.parse(text) : null
}

/** 建立專案（若不存在）並把 amy、bob 加為成員。兩者需先登入過一次。 */
export async function seedProject(page: Page, key: string, name: string) {
  for (const [user, password] of [['amy', 'amy-pass'], ['bob', 'bob-pass']]) await api(page, 'POST', '/login', { username: user, password })
  await api(page, 'POST', '/login', { username: 'admin', password: 'admin-password-1' })
  await api(page, 'POST', '/projects', { key, name })
  const users = (await api(page, 'GET', '/users')) as { id: number; username: string }[]
  for (const u of users.filter((u) => u.username !== 'admin')) await api(page, 'POST', `/projects/${key}/actors`, { roleId: 2, userId: u.id })
  await page.context().clearCookies()
  return users
}
