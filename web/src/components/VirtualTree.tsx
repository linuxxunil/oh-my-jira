import { draggable, dropTargetForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter'
import { combine } from '@atlaskit/pragmatic-drag-and-drop/combine'
import { useVirtualizer } from '@tanstack/react-virtual'
import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'

export type DropZone = 'before' | 'inside' | 'after'

export interface TreeRow {
  id: string
  depth: number
  hasChildren: boolean
  collapsed: boolean
}

interface Props<R extends TreeRow> {
  rows: R[]
  height: number
  columns: { key: string; title: ReactNode; width: number; render: (row: R) => ReactNode }[]
  selected: string | null
  onSelect: (id: string) => void
  onToggle: (id: string) => void
  onDrop?: (sourceId: string, targetId: string, zone: DropZone) => void
  onKey?: (e: KeyboardEvent, row: R) => void
}

const ROW = 32

/** 虛擬捲動的樹狀表格。列以 top 定位（不用 transform），拖放量測才正確。 */
export function VirtualTree<R extends TreeRow>(p: Props<R>) {
  const scroller = useRef<HTMLDivElement>(null)
  const virt = useVirtualizer({ count: p.rows.length, getScrollElement: () => scroller.current, estimateSize: () => ROW, overscan: 10 })

  const move = (delta: number) => {
    const at = p.rows.findIndex((r) => r.id === p.selected)
    const next = Math.max(0, Math.min(p.rows.length - 1, at + delta))
    if (p.rows[next]) {
      p.onSelect(p.rows[next].id)
      virt.scrollToIndex(next)
    }
  }
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.target !== e.currentTarget) return
    const row = p.rows.find((r) => r.id === p.selected)
    if (!e.altKey && e.key === 'ArrowDown') move(1)
    else if (!e.altKey && e.key === 'ArrowUp') move(-1)
    else if (!e.altKey && e.key === 'ArrowRight' && row?.hasChildren && row.collapsed) p.onToggle(row.id)
    else if (!e.altKey && e.key === 'ArrowLeft' && row?.hasChildren && !row.collapsed) p.onToggle(row.id)
    else {
      if (row) p.onKey?.(e, row)
      return
    }
    e.preventDefault()
  }

  const width = p.columns.reduce((a, c) => a + c.width, 0)
  return (
    <div>
      <div ref={scroller} className="tree" style={{ height: p.height }} tabIndex={0} onKeyDown={onKeyDown} role="treegrid">
        {/* 表頭放在捲動區內，欄位超出寬度時與內容一起左右捲動 */}
        <div className="tree-head muted" style={{ minWidth: width }}>
          {p.columns.map((c) => (
            <div key={c.key} className="tree-cell" style={{ width: c.width }}>
              {c.title}
            </div>
          ))}
        </div>
        <div style={{ height: virt.getTotalSize(), position: 'relative', minWidth: width }}>
          {virt.getVirtualItems().map((v) => (
            <Row key={p.rows[v.index].id} top={v.start} row={p.rows[v.index]} tree={p} />
          ))}
        </div>
      </div>
    </div>
  )
}

function Row<R extends TreeRow>({ top, row, tree }: { top: number; row: R; tree: Props<R> }) {
  const ref = useRef<HTMLDivElement>(null)
  const [zone, setZone] = useState<DropZone | null>(null)
  const drop = useRef(tree.onDrop)
  drop.current = tree.onDrop
  const enabled = !!tree.onDrop
  useEffect(() => {
    if (!enabled) return
    const zoneAt = (clientY: number): DropZone => {
      const r = ref.current!.getBoundingClientRect()
      const f = (clientY - r.top) / r.height
      return f < 0.25 ? 'before' : f > 0.75 ? 'after' : 'inside'
    }
    return combine(
      draggable({ element: ref.current!, getInitialData: () => ({ treeRow: row.id }) }),
      dropTargetForElements({
        element: ref.current!,
        canDrop: ({ source }) => typeof source.data.treeRow === 'string' && source.data.treeRow !== row.id,
        onDrag: ({ location }) => setZone(zoneAt(location.current.input.clientY)),
        onDragLeave: () => setZone(null),
        onDrop: ({ source, location }) => {
          setZone(null)
          drop.current?.(source.data.treeRow as string, row.id, zoneAt(location.current.input.clientY))
        },
      }),
    )
  }, [row.id, enabled])
  return (
    <div
      ref={ref}
      role="row"
      data-row={row.id}
      data-depth={row.depth}
      aria-selected={tree.selected === row.id}
      className={`tree-row${tree.selected === row.id ? ' selected' : ''}${zone ? ' drop-' + zone : ''}`}
      style={{ top }}
      onClick={() => tree.onSelect(row.id)}
    >
      {tree.columns.map((c, i) => (
        <div key={c.key} className="tree-cell" style={{ width: c.width, paddingLeft: i === 0 ? 8 + row.depth * 20 : 8 }}>
          {i === 0 && (
            <span
              className="tree-toggle"
              onClick={(e) => {
                e.stopPropagation()
                if (row.hasChildren) tree.onToggle(row.id)
              }}
            >
              {row.hasChildren ? (row.collapsed ? '▸' : '▾') : ''}
            </span>
          )}
          {c.render(row)}
        </div>
      ))}
    </div>
  )
}
