import { describe, expect, it } from 'vitest'
import en from './en'
import zh from './zh-TW'

const holes = (s: string) => [...s.matchAll(/\{\w+\}/g)].map((m) => m[0]).sort()

describe('語系檔', () => {
  it('鍵值一致且沒有空字串', () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(zh).sort())
    for (const v of [...Object.values(en), ...Object.values(zh)]) expect(v.trim()).not.toBe('')
  })
  it('參數一致', () => {
    for (const [k, v] of Object.entries(zh)) expect(holes(en[k as keyof typeof zh]), k).toEqual(holes(v))
  })
})
