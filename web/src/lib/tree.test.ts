import { expect, test } from 'vitest'
import { keyMove, visibleRows } from './tree'

const rows = [{ id: 'a', parentId: '' }, { id: 'b', parentId: 'a' }, { id: 'c', parentId: 'b' }, { id: 'd', parentId: 'a' }, { id: 'e', parentId: '' }]

test('收合後隱藏整個子樹', () => {
  expect(visibleRows(rows, new Set(['a'])).map((r) => r.id)).toEqual(['a', 'e'])
  expect(visibleRows(rows, new Set(['b'])).map((r) => r.id)).toEqual(['a', 'b', 'd', 'e'])
})

test('鍵盤移動', () => {
  expect(keyMove(rows, 'd', 'up')).toEqual({ targetId: 'b', zone: 'before' })
  expect(keyMove(rows, 'd', 'indent')).toEqual({ targetId: 'b', zone: 'inside' })
  expect(keyMove(rows, 'c', 'outdent')).toEqual({ targetId: 'b', zone: 'after' })
  expect(keyMove(rows, 'a', 'down')).toEqual({ targetId: 'e', zone: 'after' })
  expect(keyMove(rows, 'a', 'up')).toBeNull()
})
