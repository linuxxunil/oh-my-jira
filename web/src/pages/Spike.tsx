import { Table } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { DragBoard, type Move } from '../components/DragBoard'
import { api } from '../lib/api'
import { VirtualTree, type DropZone } from '../components/VirtualTree'

/** 任務 2.3 的技術驗證頁（假資料），只在開發環境提供。 */
export default function SpikeGate() {
  const meta = useQuery({ queryKey: ['meta'], queryFn: () => api<{ env: string }>('/meta') })
  return meta.data?.env === 'dev' ? <Spike /> : null
}

function Spike() {
  const [cols, setCols] = useState<Record<string, string[]>>({ todo: ['A', 'B', 'C'], doing: ['D'], done: [] })
  const move = (m: Move) =>
    setCols((old) => {
      const next = Object.fromEntries(Object.entries(old).map(([k, v]) => [k, v.filter((c) => c !== m.cardId)]))
      const at = m.beforeId ? next[m.toColumn].indexOf(m.beforeId) : next[m.toColumn].length
      next[m.toColumn].splice(at, 0, m.cardId)
      return next
    })

  const [order, setOrder] = useState(() => Array.from({ length: 5000 }, (_, i) => ({ id: 'n' + i, depth: i % 10 === 0 ? 0 : 1 })))
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const [selected, setSelected] = useState<string | null>(null)
  const rows = useMemo(() => {
    let hidden = false
    return order.flatMap((n, i) => {
      if (n.depth === 0) hidden = false
      if (hidden) return []
      const hasChildren = (order[i + 1]?.depth ?? 0) > n.depth
      if (n.depth === 0 && collapsed.has(n.id)) hidden = true
      return [{ ...n, hasChildren, collapsed: collapsed.has(n.id) }]
    })
  }, [order, collapsed])
  const drop = (src: string, dst: string, zone: DropZone) =>
    setOrder((old) => {
      const moving = old.find((n) => n.id === src)!
      const rest = old.filter((n) => n.id !== src)
      const at = rest.findIndex((n) => n.id === dst)
      rest.splice(zone === 'before' ? at : at + 1, 0, { ...moving, depth: zone === 'inside' ? 1 : rest[at].depth })
      return rest
    })

  return (
    <main className="page">
      <DragBoard
        columns={Object.entries(cols).map(([id, cards]) => ({ id, title: id, cards }))}
        cardId={(c) => c}
        renderCard={(c) => c}
        onMove={move}
      />
      <Table size="small" pagination={false} columns={[{ title: 'Semi Table', dataIndex: 'v' }]} dataSource={[{ key: 1, v: 'ok' }]} />
      <VirtualTree
        rows={rows}
        height={400}
        selected={selected}
        onSelect={setSelected}
        onToggle={(id) => setCollapsed((s) => new Set(s.has(id) ? [...s].filter((x) => x !== id) : [...s, id]))}
        onDrop={drop}
        columns={[{ key: 'id', title: 'id', width: 300, render: (r) => r.id }]}
      />
    </main>
  )
}
