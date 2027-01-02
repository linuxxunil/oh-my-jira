import { Button, Input, Modal, Select, Tag } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { DragBoard, type Move } from '../../components/DragBoard'
import { useT } from '../../i18n'
import { api, ApiError } from '../../lib/api'
import { errorText, showError, useAction } from '../../lib/hooks'
import { IssueCard } from './IssueCard'
import type { Backlog, Sprint } from './types'

const today = (plusDays = 0) => new Date(Date.now() + plusDays * 86_400_000).toISOString().slice(0, 10)

function StartDialog({ sprint, onClose, onDone }: { sprint: Sprint; onClose: () => void; onDone: () => void }) {
  const { t } = useT()
  const [form, setForm] = useState({ name: sprint.name, goal: sprint.goal, start: today(), end: today(14) })
  const start = async () => {
    try {
      const body = { name: form.name, goal: form.goal, startAt: new Date(form.start).toISOString(), endAt: new Date(form.end + 'T23:59:59').toISOString() }
      await api(`/sprints/${sprint.id}`, { method: 'PUT', body })
      await api(`/sprints/${sprint.id}/start`, { body })
      onDone()
      onClose()
    } catch (e) {
      showError(e)
    }
  }
  return (
    <Modal title={t('sprint.start')} visible onCancel={onClose} onOk={start} okText={t('sprint.start')} cancelText={t('common.cancel')}>
      <div className="stack">
        <Input aria-label={t('sprint.name')} value={form.name} onChange={(name) => setForm({ ...form, name })} />
        <Input aria-label={t('sprint.goal')} placeholder={t('sprint.goal')} value={form.goal} onChange={(goal) => setForm({ ...form, goal })} />
        <Input aria-label={t('sprint.startDate')} type="date" value={form.start} onChange={(start) => setForm({ ...form, start })} />
        <Input aria-label={t('sprint.endDate')} type="date" value={form.end} onChange={(end) => setForm({ ...form, end })} />
      </div>
    </Modal>
  )
}

function CompleteDialog({ sprint, unfinished, others, onClose, onDone }: { sprint: Sprint; unfinished: number; others: Sprint[]; onClose: () => void; onDone: () => void }) {
  const { t } = useT()
  const [moveTo, setMoveTo] = useState<string | number>('backlog')
  const complete = async () => {
    try {
      await api(`/sprints/${sprint.id}/complete`, { body: { moveTo } })
      onDone()
      onClose()
    } catch (e) {
      showError(e)
      if (e instanceof ApiError) onDone()
    }
  }
  return (
    <Modal title={`${t('sprint.complete')}：${sprint.name}`} visible onCancel={onClose} onOk={complete} okText={t('sprint.complete')} cancelText={t('common.cancel')}>
      <div className="stack">
        <p>{t('sprint.unfinished', { count: unfinished })}</p>
        {unfinished > 0 && (
          <Select aria-label={t('sprint.moveTo')} style={{ width: '100%' }} value={moveTo as string} onChange={(v) => setMoveTo(v as string | number)}
            optionList={[{ value: 'backlog', label: 'Backlog' }, ...others.map((s) => ({ value: s.id, label: s.name }))]} />
        )}
      </div>
    </Modal>
  )
}

export function BacklogView({ id }: { id: string }) {
  const { t } = useT()
  const act = useAction()
  const query = useQuery({ queryKey: ['board', id, 'backlog'], queryFn: () => api<Backlog>(`/boards/${id}/backlog`), staleTime: 0 })
  const [starting, setStarting] = useState<Sprint>()
  const [completing, setCompleting] = useState<Sprint>()
  if (query.error) return <p role="alert">{errorText(query.error)}</p>
  if (!query.data) return <p>{t('common.loading')}</p>
  const data = query.data
  const reload = () => { query.refetch().catch(showError) }
  const groups = [...data.sprints.map((s) => ({ id: `s${s.sprint.id}`, sprint: s.sprint as Sprint | null, cards: s.cards })), { id: 'backlog', sprint: null, cards: data.cards }]
  const hasActive = data.sprints.some((s) => s.sprint.state === 'active')

  const move = async (m: Move) => {
    const target = groups.find((g) => g.id === m.toColumn)!
    const rest = target.cards.filter((c) => c.key !== m.cardId)
    const body: Record<string, unknown> = m.beforeId ? { beforeKey: m.beforeId } : rest.length ? { afterKey: rest[rest.length - 1].key } : {}
    if (m.fromColumn !== m.toColumn) body.sprint = target.sprint?.id ?? null
    await act(() => api(`/issues/${m.cardId}/schedule`, { method: 'PUT', body }))
    reload()
  }

  return (
    <div className="backlog">
      {data.board.canManage && <div className="row"><Button onClick={async () => { await act(() => api(`/boards/${id}/sprints`, { body: {} })); reload() }}>{t('sprint.create')}</Button></div>}
      <DragBoard
        scope="backlog"
        columns={groups.map((g) => ({
          id: g.id, cards: g.cards,
          title: (
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <span>
                <strong>{g.sprint?.name ?? 'Backlog'}</strong> <span className="muted">{t('sprint.count', { count: g.cards.length })}</span>
                {g.sprint?.state === 'active' && <Tag color="blue">{t('sprint.active')}</Tag>}
              </span>
              {g.sprint && data.board.canManage && (
                <span className="row">
                  {g.sprint.state === 'future' && <>
                    <Button size="small" disabled={hasActive} onClick={() => setStarting(g.sprint!)}>{t('sprint.start')}</Button>
                    <Button size="small" theme="borderless" type="danger" onClick={async () => { await act(() => api(`/sprints/${g.sprint!.id}`, { method: 'DELETE' })); reload() }}>{t('common.remove')}</Button>
                  </>}
                  {g.sprint.state === 'active' && <Button size="small" onClick={() => setCompleting(g.sprint!)}>{t('sprint.complete')}</Button>}
                </span>
              )}
            </div>
          ),
        }))}
        cardId={(c) => c.key}
        renderCard={(c) => <IssueCard card={c} />}
        onMove={move}
      />
      {data.truncated && <p className="muted">{t('board.truncated')}</p>}
      {starting && <StartDialog sprint={starting} onClose={() => setStarting(undefined)} onDone={reload} />}
      {completing && (
        <CompleteDialog sprint={completing} onClose={() => setCompleting(undefined)} onDone={reload}
          unfinished={data.sprints.find((s) => s.sprint.id === completing.id)?.cards.filter((c) => c.statusCategory !== 'done').length ?? 0}
          others={data.sprints.map((s) => s.sprint).filter((s) => s.id !== completing.id)} />
      )}
    </div>
  )
}
