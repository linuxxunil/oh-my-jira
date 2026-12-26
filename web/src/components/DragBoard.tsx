import { draggable, dropTargetForElements, monitorForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter'
import { combine } from '@atlaskit/pragmatic-drag-and-drop/combine'
import { attachClosestEdge, extractClosestEdge } from '@atlaskit/pragmatic-drag-and-drop-hitbox/closest-edge'
import { useEffect, useRef, useState, type ReactNode } from 'react'

export interface BoardColumn<C> {
  id: string
  title: ReactNode
  exceeded?: boolean
  cards: C[]
}

export interface Move {
  cardId: string
  fromColumn: string
  toColumn: string
  /** 放在這張卡之前；null 表示放到欄尾。 */
  beforeId: string | null
}

interface Props<C> {
  /** 同一頁有多個看板（泳道）時用來隔離拖放。 */
  scope?: string
  columns: BoardColumn<C>[]
  cardId: (c: C) => string
  renderCard: (c: C) => ReactNode
  onMove: (m: Move) => void
}

export function DragBoard<C>({ scope = 'board', columns, cardId, renderCard, onMove }: Props<C>) {
  const latest = useRef({ columns, cardId, onMove })
  latest.current = { columns, cardId, onMove }
  useEffect(
    () =>
      monitorForElements({
        canMonitor: ({ source }) => source.data.scope === scope,
        onDrop: ({ source, location }) => {
          const target = location.current.dropTargets[0]
          if (!target) return
          const { columns, cardId, onMove } = latest.current
          const toColumn = target.data.column as string
          const col = columns.find((c) => c.id === toColumn)
          if (!col) return
          let beforeId: string | null = null
          if (target.data.card) {
            const ids = col.cards.map(cardId)
            const at = ids.indexOf(target.data.card as string)
            beforeId = extractClosestEdge(target.data) === 'top' ? ids[at] : (ids[at + 1] ?? null)
          }
          const moved = source.data.card as string
          if (beforeId === moved) return
          onMove({ cardId: moved, fromColumn: source.data.column as string, toColumn, beforeId })
        },
      }),
    [scope],
  )
  return (
    <div className="board">
      {columns.map((col) => (
        <Column key={col.id} scope={scope} column={col}>
          {col.cards.map((c) => (
            <Card key={cardId(c)} scope={scope} id={cardId(c)} column={col.id}>
              {renderCard(c)}
            </Card>
          ))}
        </Column>
      ))}
    </div>
  )
}

function Column<C>({ scope, column, children }: { scope: string; column: BoardColumn<C>; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [over, setOver] = useState(false)
  useEffect(
    () =>
      dropTargetForElements({
        element: ref.current!,
        canDrop: ({ source }) => source.data.scope === scope,
        getData: () => ({ column: column.id }),
        onDragEnter: () => setOver(true),
        onDragLeave: () => setOver(false),
        onDrop: () => setOver(false),
      }),
    [scope, column.id],
  )
  return (
    <div ref={ref} className={`board-col${over ? ' over' : ''}${column.exceeded ? ' exceeded' : ''}`} data-column={column.id}>
      <header>{column.title}</header>
      {children}
    </div>
  )
}

function Card({ scope, id, column, children }: { scope: string; id: string; column: string; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [dragging, setDragging] = useState(false)
  const [edge, setEdge] = useState<string | null>(null)
  useEffect(
    () =>
      combine(
        draggable({
          element: ref.current!,
          getInitialData: () => ({ scope, card: id, column }),
          onDragStart: () => setDragging(true),
          onDrop: () => setDragging(false),
        }),
        dropTargetForElements({
          element: ref.current!,
          canDrop: ({ source }) => source.data.scope === scope,
          getData: ({ input, element }) => attachClosestEdge({ column, card: id }, { input, element, allowedEdges: ['top', 'bottom'] }),
          onDrag: ({ self }) => setEdge(extractClosestEdge(self.data)),
          onDragLeave: () => setEdge(null),
          onDrop: () => setEdge(null),
        }),
      ),
    [scope, id, column],
  )
  return (
    <div
      ref={ref}
      data-card={id}
      className={`board-card${dragging ? ' dragging' : ''}${edge === 'top' ? ' over-top' : ''}${edge === 'bottom' ? ' over-bottom' : ''}`}
    >
      {children}
    </div>
  )
}
