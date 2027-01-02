import { Toast } from '@douyinfe/semi-ui-19'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { translate } from '../i18n'
import { api, ApiError } from './api'
import type { Lookups, Project, ProjectConfig, User } from './types'

export const useMeta = () => useQuery({ queryKey: ['meta'], queryFn: () => api<{ env: string }>('/meta'), staleTime: Infinity })
export const useMe = () => useQuery({ queryKey: ['me'], queryFn: () => api<User>('/me') })
export const useProjects = () => useQuery({ queryKey: ['projects'], queryFn: () => api<Project[]>('/projects') })
export const useLookups = () => useQuery({ queryKey: ['lookups'], queryFn: () => api<Lookups>('/lookups') })
export const useProjectConfig = (key: string | undefined) =>
  useQuery({ queryKey: ['config', key], queryFn: () => api<ProjectConfig>(`/projects/${key}/config`), enabled: !!key })

export function errorText(e: unknown): string {
  if (!(e instanceof ApiError)) return e instanceof Error ? e.message : String(e)
  const specific = translate('error.' + e.code, e.params)
  const field = e.params.field ? translate('field.' + e.params.field) : ''
  if (specific !== 'error.' + e.code) return field ? `${field}：${specific}` : specific
  return translate('error.generic', { code: e.code })
}

export const showError = (e: unknown) => Toast.error(errorText(e))

/** 執行寫入操作：失敗顯示訊息，成功後讓快取失效。 */
export function useAction() {
  const queries = useQueryClient()
  return async (fn: () => Promise<unknown>, ...invalidate: unknown[][]): Promise<boolean> => {
    try {
      await fn()
    } catch (e) {
      showError(e)
      return false
    }
    await Promise.all(invalidate.map((queryKey) => queries.invalidateQueries({ queryKey })))
    return true
  }
}

export type Shortcut = 'c' | '/' | 'e' | 'a' | 'i' | 'm' | '?'
const shortcutEvent = 'ohj:shortcut'

/** 全域按鍵：在輸入框、可編輯區域或開啟的對話框中不觸發。 */
export function useShortcutSource() {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return
      const target = e.target as HTMLElement
      if (target.closest('input, textarea, select, [contenteditable="true"], [role="dialog"], [role="listbox"], .tree')) return
      if (!['c', '/', 'e', 'a', 'i', 'm', '?'].includes(e.key)) return
      e.preventDefault()
      window.dispatchEvent(new CustomEvent(shortcutEvent, { detail: e.key }))
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])
}

export function useShortcut(key: Shortcut, fn: () => void) {
  const latest = useRef(fn)
  latest.current = fn
  useEffect(() => {
    const on = (e: Event) => (e as CustomEvent).detail === key && latest.current()
    window.addEventListener(shortcutEvent, on)
    return () => window.removeEventListener(shortcutEvent, on)
  }, [key])
}

export const formatTime = (iso: string) => new Date(iso).toLocaleString(document.documentElement.lang || 'zh-Hant', { dateStyle: 'medium', timeStyle: 'short' })
