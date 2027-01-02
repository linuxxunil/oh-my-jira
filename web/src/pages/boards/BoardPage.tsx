import { Banner, Button, Input, InputNumber, Modal, Select, Tabs, TabPane, Tag } from '@douyinfe/semi-ui-19'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { DragBoard, type Move } from '../../components/DragBoard'
import { TransitionDialog } from '../../components/TransitionButtons'
import { useT } from '../../i18n'
import { api } from '../../lib/api'
import { errorText, formatTime, showError, useAction, useLookups } from '../../lib/hooks'
import type { Issue, Transition } from '../../lib/types'
import { BacklogView } from './Backlog'
import { BurndownView } from './BurndownView'
import { IssueCard } from './IssueCard'
import type { Board, BoardView, Card, Column } from './types'

function ColumnSettings({ board, onClose }: { board: Board; onClose: () => void }) {
  const { t } = useT()
  const act = useAction()
  const navigate = useNavigate()
  const statuses = useLookups().data?.statuses ?? []
  const [name, setName] = useState(board.name)
  const [columns, setColumns] = useState<Column[]>(board.columns)
  const [swimlane, setSwimlane] = useState(board.swimlane)
  const [filters, setFilters] = useState(board.quickFilters)
  const setFilter = (at: number, change: Partial<Board['quickFilters'][number]>) => setFilters(filters.map((f, i) => (i === at ? { ...f, ...change } : f)))
  const update = (at: number, change: Partial<Column>) => setColumns(columns.map((c, i) => (i === at ? { ...c, ...change } : c)))
  return (
    <Modal title={t('board.settings')} visible width={720} onCancel={onClose} okText={t('common.save')} cancelText={t('common.cancel')}
      onOk={async () => { if (await act(() => api(`/boards/${board.id}`, { method: 'PUT', body: { name, columns, swimlane, quickFilters: filters } }), ['board'])) onClose() }}>
      <div className="stack">
        <Input aria-label={t('board.name')} value={name} onChange={setName} />
        {columns.map((c, i) => (
          <div className="row" key={i} data-testid={`column-setting-${i}`}>
            <Input aria-label={t('board.columnName')} style={{ width: 130 }} value={c.name} onChange={(v) => update(i, { name: v })} />
            <Select multiple aria-label={t('board.statuses')} style={{ width: 300 }} value={c.statusIds} optionList={statuses.map((s) => ({ value: s.id, label: s.name }))} onChange={(v) => update(i, { statusIds: v as number[] })} />
            <label className="row">{t('board.wip')}<InputNumber aria-label={t('board.wip')} min={0} style={{ width: 80 }} value={c.wipLimit} onNumberChange={(v) => update(i, { wipLimit: v || 0 })} /></label>
            <Button theme="borderless" type="danger" onClick={() => setColumns(columns.filter((_, x) => x !== i))}>{t('common.remove')}</Button>
          </div>
        ))}
        <label className="row">{t('board.swimlane')}
          <Select aria-label={t('board.swimlane')} style={{ width: 200 }} value={swimlane} onChange={(v) => setSwimlane(v as Board['swimlane'])}
            optionList={[{ value: '', label: t('common.none') }, { value: 'epic', label: 'Epic' }, { value: 'assignee', label: t('field.assigneeId') }]} />
        </label>
        {filters.map((f, i) => (
          <div className="row" key={i} data-testid={`quick-setting-${i}`}>
            <Input aria-label={t('board.filterName')} placeholder={t('board.filterName')} style={{ width: 160 }} value={f.name} onChange={(v) => setFilter(i, { name: v })} />
            <Input aria-label="JQL" placeholder="JQL" style={{ width: 400 }} value={f.jql} onChange={(v) => setFilter(i, { jql: v })} />
            <Button theme="borderless" type="danger" onClick={() => setFilters(filters.filter((_, x) => x !== i))}>{t('common.remove')}</Button>
          </div>
        ))}
        <div><Button onClick={() => setFilters([...filters, { name: '', jql: '' }])}>{t('board.addFilter')}</Button></div>
        <div className="row">
          <Button onClick={() => setColumns([...columns, { name: '', statusIds: [], wipLimit: 0 }])}>{t('board.addColumn')}</Button>
          <Button type="danger" onClick={() => Modal.confirm({
            title: t('board.delete', { name: board.name }), okText: t('common.remove'), cancelText: t('common.cancel'),
            onOk: async () => { if (await act(() => api(`/boards/${board.id}`, { method: 'DELETE' }), ['boards'])) navigate({ to: '/boards' }) },
          })}>{t('board.deleteButton')}</Button>
        </div>
      </div>
    </Modal>
  )
}

interface Pending { issue: Issue; choices: Transition[]; after: () => Promise<unknown> }

function ActiveBoard({ view, reload }: { view: BoardView; reload: () => Promise<unknown> }) {
  const { t } = useT()
  const [pending, setPending] = useState<Pending>()
  const [chosen, setChosen] = useState<Transition>()
  // 拖放後先在畫面上移動，伺服器回應後以實際結果為準
  const [optimistic, setOptimistic] = useState<Move>()
  const cards = view.cards.map((c) => (optimistic?.cardId === c.key ? { ...c, statusId: view.board.columns[Number(optimistic.toColumn)].statusIds[0] } : c))
  const columns = view.board.columns.map((c, i) => {
    const own = cards.filter((card) => c.statusIds.includes(card.statusId))
    if (optimistic?.toColumn === String(i) && optimistic.beforeId) {
      const moved = own.findIndex((x) => x.key === optimistic.cardId)
      if (moved >= 0) {
        const [m] = own.splice(moved, 1)
        const at = own.findIndex((x) => x.key === optimistic.beforeId)
        own.splice(at < 0 ? own.length : at, 0, m)
      }
    }
    const exceeded = c.wipLimit > 0 && own.length > c.wipLimit
    return {
      id: String(i), cards: own, exceeded,
      title: <>{c.name} <span className="muted">{own.length}{c.wipLimit > 0 && ` / ${c.wipLimit}`}</span>{exceeded && <Tag color="red">{t('board.wipExceeded')}</Tag>}</>,
    }
  })

  // 狀態不在任何欄位的卡片不能無聲消失
  const hidden = cards.filter((card) => !view.board.columns.some((c) => c.statusIds.includes(card.statusId)))

  const [closed, setClosed] = useState<string[]>([])
  const laneOf = (c: Card) => (view.board.swimlane === 'epic' ? c.epicId : c.assigneeId)
  const laneName = (c: Card) => (view.board.swimlane === 'epic' ? c.epicName : c.assigneeName)
  // 有值的泳道依名稱排列，未指定者放最後
  const lanes = view.board.swimlane
    ? [...new Map(cards.map((c) => [laneOf(c), laneName(c)]))].sort(([, a], [, b]) => (a ? (b ? a.localeCompare(b) : -1) : 1))
    : []

  const move = async (m: Move, shown = columns) => {
    const card = view.cards.find((c) => c.key === m.cardId)!
    const target = view.board.columns[Number(m.toColumn)]
    const column = shown[Number(m.toColumn)].cards.filter((c) => c.key !== m.cardId)
    // 放到欄尾時排在該欄最後一張之後
    const rank = () => m.beforeId
      ? api(`/issues/${m.cardId}/schedule`, { method: 'PUT', body: { beforeKey: m.beforeId } })
      : column.length ? api(`/issues/${m.cardId}/schedule`, { method: 'PUT', body: { afterKey: column[column.length - 1].key } }) : Promise.resolve()
    setOptimistic(m)
    try {
      if (!target.statusIds.includes(card.statusId)) {
        const { issue, transitions } = await api<{ issue: Issue; transitions: Transition[] }>(`/issues/${m.cardId}`)
        const choices = transitions.filter((x) => target.statusIds.includes(x.to))
        if (!choices.length) throw new Error(t('board.noTransition', { column: target.name }))
        if (choices.length > 1 || choices[0].screen?.length) {
          setPending({ issue, choices, after: rank })
          if (choices.length === 1) setChosen(choices[0])
          return
        }
        await api(`/issues/${m.cardId}/transitions`, { body: { transitionId: choices[0].id, fields: {} } })
      }
      await rank()
    } catch (e) {
      showError(e)
    }
    await reload()
    setOptimistic(undefined)
  }

  const finish = async () => {
    const after = pending!.after
    setPending(undefined)
    setChosen(undefined)
    // 取消對話框時狀態沒有改變，排序也不動
    const { issue } = await api<{ issue: Issue }>(`/issues/${pending!.issue.key}`)
    if (issue.statusId !== pending!.issue.statusId) await after().catch(showError)
    await reload()
    setOptimistic(undefined)
  }

  return (
    <>
      {hidden.length > 0 && (
        <Banner type="warning" closeIcon={null} description={
          <div className="row">{t('board.unmapped', { count: hidden.length })}{hidden.map((c) => <a key={c.key} href={`/browse/${c.key}`}>{c.key}（{c.statusName}）</a>)}</div>
        } />
      )}
      {!view.board.swimlane && <DragBoard columns={columns} cardId={(c) => c.key} renderCard={(c) => <IssueCard card={c} />} onMove={move} />}
      {view.board.swimlane && (
        <>
          <div className="lane-heads">{columns.map((c) => <div key={c.id}>{c.title}</div>)}</div>
          {lanes.map(([lane, name]) => {
            const key = String(lane ?? 'none')
            const own = columns.map((c) => ({ ...c, cards: c.cards.filter((card) => (laneOf(card) ?? null) === lane) }))
            const open = !closed.includes(key)
            return (
              <section className="lane" key={key} data-testid="lane">
                <button type="button" aria-expanded={open} onClick={() => setClosed(open ? [...closed, key] : closed.filter((x) => x !== key))}>
                  {open ? '▾' : '▸'} {name ?? t('board.noLane')} <span className="muted">{own.reduce((n, c) => n + c.cards.length, 0)}</span>
                </button>
                {open && <DragBoard scope={`lane-${key}`} columns={own} cardId={(c) => c.key} renderCard={(c) => <IssueCard card={c} />} onMove={(m) => move(m, own)} />}
              </section>
            )
          })}
        </>
      )}
      {pending && !chosen && (
        <Modal title={t('board.chooseTransition')} visible footer={null} onCancel={finish}>
          <div className="row">{pending.choices.map((x) => (
            <Button key={x.id} onClick={async () => {
              if (x.screen?.length) return setChosen(x)
              await api(`/issues/${pending.issue.key}/transitions`, { body: { transitionId: x.id, fields: {} } }).catch(showError)
              await finish()
            }}>{x.name}</Button>
          ))}</div>
        </Modal>
      )}
      {pending && chosen && <TransitionDialog issue={pending.issue} transition={chosen} onClose={finish} />}
    </>
  )
}

export default function BoardPage() {
  const { t } = useT()
  const { id } = useParams({ strict: false }) as { id: string }
  const queries = useQueryClient()
  const [settings, setSettings] = useState(false)
  const [tab, setTab] = useState<string>()
  const [quick, setQuick] = useState<number[]>([])
  const view = useQuery({
    queryKey: ['board', id, 'view', quick],
    queryFn: () => api<BoardView>(`/boards/${id}?${quick.map((n) => `quick=${n}`).join('&')}`),
    refetchInterval: 15_000,
    placeholderData: (previous) => previous,
  })
  if (view.error) return <Banner type="warning" closeIcon={null} description={errorText(view.error)} />
  if (!view.data) return <p>{t('common.loading')}</p>
  const { board, sprint } = view.data
  const scrum = board.type === 'scrum'
  const active = tab ?? (scrum && !sprint ? 'backlog' : 'board')
  const reload = () => queries.invalidateQueries({ queryKey: ['board', id] })
  return (
    <>
      <div className="row" style={{ justifyContent: 'space-between' }}>
        <h2>{board.name}</h2>
        {board.canManage && <Button onClick={() => setSettings(true)}>{t('board.settings')}</Button>}
      </div>
      {view.data.truncated && <Banner type="warning" closeIcon={null} description={t('board.truncated')} />}
      <Tabs type="line" activeKey={active} onChange={(k) => { setTab(k); reload() }} keepDOM={false}>
        {scrum && <TabPane tab="Backlog" itemKey="backlog"><BacklogView id={id} /></TabPane>}
        <TabPane tab={t('board.board')} itemKey="board">
          {scrum && sprint && (
            <p><strong>{sprint.name}</strong> <span className="muted">{sprint.goal} {sprint.endAt && t('sprint.ends', { date: formatTime(sprint.endAt) })}</span></p>
          )}
          {board.quickFilters.length > 0 && (
            <div className="row" style={{ marginBottom: 8 }}>
              {board.quickFilters.map((f, i) => (
                <Button key={i} size="small" theme={quick.includes(i) ? 'solid' : 'light'} aria-pressed={quick.includes(i)}
                  onClick={() => setQuick(quick.includes(i) ? quick.filter((x) => x !== i) : [...quick, i])}>{f.name}</Button>
              ))}
            </div>
          )}
          {scrum && !sprint ? <p className="muted">{t('sprint.noActive')}</p> : <ActiveBoard view={view.data} reload={reload} />}
        </TabPane>
        {scrum && <TabPane tab="Burndown" itemKey="burndown"><BurndownView id={id} /></TabPane>}
      </Tabs>
      {settings && <ColumnSettings board={board} onClose={() => setSettings(false)} />}
    </>
  )
}
