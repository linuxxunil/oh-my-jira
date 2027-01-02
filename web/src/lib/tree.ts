export interface Linked { id: string; parentId: string }
export type Zone = 'before' | 'inside' | 'after'
export type KeyMove = 'up' | 'down' | 'indent' | 'outdent'

/** 去掉已收合列的子孫。rows 需為前序。 */
export function visibleRows<R extends Linked>(rows: R[], collapsed: Set<string>): (R & { hasChildren: boolean; collapsed: boolean })[] {
  const parents = new Set(rows.map((r) => r.parentId))
  const hidden = new Set<string>()
  const out: (R & { hasChildren: boolean; collapsed: boolean })[] = []
  for (const r of rows) {
    if (hidden.has(r.parentId) || collapsed.has(r.parentId)) {
      hidden.add(r.id)
      continue
    }
    out.push({ ...r, hasChildren: parents.has(r.id), collapsed: collapsed.has(r.id) })
  }
  return out
}

/** 把鍵盤的上下移、縮排、凸排換成與拖放相同的「目標＋位置」。 */
export function keyMove(rows: Linked[], id: string, move: KeyMove): { targetId: string; zone: Zone } | null {
  const row = rows.find((r) => r.id === id)
  if (!row) return null
  const siblings = rows.filter((r) => r.parentId === row.parentId)
  const at = siblings.findIndex((r) => r.id === id)
  const prev = siblings[at - 1]
  const next = siblings[at + 1]
  if (move === 'up') return prev ? { targetId: prev.id, zone: 'before' } : null
  if (move === 'down') return next ? { targetId: next.id, zone: 'after' } : null
  if (move === 'indent') return prev ? { targetId: prev.id, zone: 'inside' } : null
  return row.parentId ? { targetId: row.parentId, zone: 'after' } : null
}
