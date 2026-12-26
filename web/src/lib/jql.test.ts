import { expect, test } from 'vitest'
import { buildJql, emptyBasic } from './jql'

test('基本條件轉 JQL 並跳脫引號', () => {
  expect(buildJql(emptyBasic)).toBe('ORDER BY updated DESC')
  expect(buildJql({ ...emptyBasic, project: ['ABC'], status: ['待辦', '完成'], assignee: 'currentUser()', text: ' 登入"頁 ' }))
    .toBe('project in ("ABC") AND status in ("待辦", "完成") AND assignee = currentUser() AND text ~ "登入\\"頁" ORDER BY updated DESC')
})
