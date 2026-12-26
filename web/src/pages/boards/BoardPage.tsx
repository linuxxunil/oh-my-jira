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
import { IssueCard } from './IssueCard'
import type { Board, BoardView, Column } from './types'

function ColumnSettings({ board, onClose }: { board: Board; onClose: () => void }) {
  const { t } = useT()
  const act = useAction()
  const navigate = useNavigate()
  const statuses = useLookups().data?.statuses ?? []
  const [name, setName] = useState(board.name)
  const [columns, setColumns] = useState<Column[]>(board.columns)
  const update = (at: number, change: Partial<Column>) => setColumns(columns.map((c, i) => (i === at ? { ...c, ...change } : c)))
  return (
    <Modal title={t('board.settings')} visible width={720} onCancel={onClose} okText={t('common.save')} cancelText={t('common.cancel')}
      onOk={async () => { if (await act(() => api(`/boards/${board.id}`, { method: 'PUT', body: { name, columns } }), ['board'])) onClose() }}>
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

  const move = async (m: Move) => {
    const card = view.cards.find((c) => c.key === m.cardId)!
    const target = view.board.columns[Number(m.toColumn)]
    const column = columns[Number(m.toColumn)].cards.filter((c) => c.key !== m.cardId)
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
      <DragBoard columns={columns} cardId={(c) => c.key} renderCard={(c) => <IssueCard card={c} />} onMove={move} />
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
  const view = useQuery({ queryKey: ['board', id], queryFn: () => api<BoardView>(`/boards/${id}`), refetchInterval: 15_000 })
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
          {scrum && !sprint ? <p className="muted">{t('sprint.noActive')}</p> : <ActiveBoard view={view.data} reload={reload} />}
        </TabPane>
      </Tabs>
      {settings && <ColumnSettings board={board} onClose={() => setSettings(false)} />}
    </>
  )
}
