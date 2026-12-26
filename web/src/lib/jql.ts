export interface Basic {
  project: string[]
  type: string[]
  status: string[]
  assignee: string | null
  text: string
}

export const emptyBasic: Basic = { project: [], type: [], status: [], assignee: null, text: '' }

const quote = (s: string) => `"${s.replaceAll('\\', '\\\\').replaceAll('"', '\\"')}"`

/** 把基本搜尋條件轉成 JQL。 */
export function buildJql(b: Basic): string {
  const parts: string[] = []
  const list = (field: string, values: string[]) => values.length && parts.push(`${field} in (${values.map(quote).join(', ')})`)
  list('project', b.project)
  list('type', b.type)
  list('status', b.status)
  if (b.assignee) parts.push(`assignee = ${b.assignee === 'currentUser()' ? b.assignee : quote(b.assignee)}`)
  if (b.text.trim()) parts.push(`text ~ ${quote(b.text.trim())}`)
  return parts.join(' AND ') + (parts.length ? ' ' : '') + 'ORDER BY updated DESC'
}
