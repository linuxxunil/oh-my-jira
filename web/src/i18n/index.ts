import { useSyncExternalStore } from 'react'
import en from './en'
import zh from './zh-TW'

export type Locale = 'zh-TW' | 'en'
export type Key = keyof typeof zh

const dicts: Record<Locale, Record<Key, string>> = { 'zh-TW': zh, en }
const listeners = new Set<() => void>()

function initial(): Locale {
  const saved = typeof localStorage === 'undefined' ? null : localStorage.getItem('ohj.locale')
  return saved === 'en' ? 'en' : 'zh-TW'
}
let current: Locale = initial()

export const getLocale = () => current

export function setLocale(l: Locale) {
  current = l
  localStorage.setItem('ohj.locale', l)
  document.documentElement.lang = l === 'en' ? 'en' : 'zh-Hant'
  listeners.forEach((f) => f())
}

export function translate(key: string, params?: Record<string, string | number>): string {
  let s: string = dicts[current][key as Key] ?? key
  for (const [k, v] of Object.entries(params ?? {})) s = s.replaceAll(`{${k}}`, String(v))
  return s
}

export function useT() {
  const locale = useSyncExternalStore(
    (f) => {
      listeners.add(f)
      return () => listeners.delete(f)
    },
    () => current,
  )
  return { t: translate as (k: Key, p?: Record<string, string | number>) => string, locale }
}
