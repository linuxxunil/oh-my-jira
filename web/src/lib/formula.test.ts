import { expect, test } from 'vitest'
import { compile } from './formula'

const vars = { original: 8, remaining: 2, spent: null, count: 4, done: 1 }

test('公式運算', () => {
  expect(compile('(original - remaining) / original * 100')!(vars)).toBe(75)
  expect(compile('round(done / count * 100)')!(vars)).toBe(25)
  expect(compile('max(remaining, 3) - -1')!(vars)).toBe(4)
  expect(compile('spent + 1')!(vars)).toBeNull()
  expect(compile('1 / 0')!(vars)).toBeNull()
})

test('不接受任意程式碼', () => {
  for (const bad of ['alert(1)', 'original;', 'constructor', '1 +', '(1', 'a.b', '']) expect(compile(bad)).toBeNull()
})
