import { useQuery } from '@tanstack/react-query'
import { api } from '../lib/api'

/** 顯示 wiki markup。HTML 由伺服器產生且已消毒（使用者文字全部跳脫）。 */
export function Wiki({ text, issueKey, version }: { text: string; issueKey?: string; version?: number }) {
  const html = useQuery({
    queryKey: ['render', issueKey, version, text],
    queryFn: () => api<string[]>('/render', { body: { texts: [text], issueKey } }),
    enabled: text !== '',
  })
  return <div className="wiki" dangerouslySetInnerHTML={{ __html: html.data?.[0] ?? '' }} />
}
