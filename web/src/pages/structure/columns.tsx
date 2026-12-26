import { Input, Select, Tag } from '@douyinfe/semi-ui-19'
import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { UserSelect } from '../../components/UserSelect'
import { translate } from '../../i18n'
import { formatDuration, parseDuration } from '../../lib/duration'
import { compile } from '../../lib/formula'
import type { Lookups } from '../../lib/types'
import { StatusTag } from '../Issue'
import type { Column, Item, Row } from './types'

export type Save = (issue: Item, field: string, before: unknown, after: unknown) => void

export const columnKeys = ['key', 'status', 'assigneeId', 'priorityId', 'duedate', 'originalEstimate', 'remainingEstimate', 'timeSpent',
  'sumOriginal', 'sumRemaining', 'sumSpent', 'count', 'progress', 'minDue', 'maxDue']

export const columnTitle = (c: Column) => c.title ?? translate(`column.${c.key}`)

const widths: Record<string, number> = { key: 110, status: 100, assigneeId: 150, priorityId: 100, duedate: 130, progress: 110 }

/** 雙擊進入編輯；Enter 或離開時儲存，Esc 取消。 */
function Editable({ can, show, editor }: { can: boolean; show: ReactNode; editor: (done: () => void) => ReactNode }) {
  const [editing, setEditing] = useState(false)
  if (editing) return <div className="cell-editor" onKeyDown={(e) => e.key === 'Escape' && setEditing(false)}>{editor(() => setEditing(false))}</div>
  return <div className={can ? 'cell editable' : 'cell'} onDoubleClick={can ? () => setEditing(true) : undefined}>{show}</div>
}

function TextEditor({ initial, type, label, onSave, done }: { initial: string; type?: string; label: string; onSave: (v: string) => void; done: () => void }) {
  const [value, setValue] = useState(initial)
  const commit = () => {
    if (value !== initial) onSave(value)
    done()
  }
  return <Input autoFocus aria-label={label} type={type} size="small" value={value} onChange={setValue} onEnterPress={commit} onBlur={commit} />
}

export function summaryCell(row: Row, save: Save) {
  if (!row.issue) return <strong>{row.kind === 'folder' ? '📁 ' : ''}{row.title || translate('common.none')}</strong>
  const i = row.issue
  if (i.restricted) return <><Link to="/browse/$key" params={{ key: i.key }}>{i.key}</Link> <Tag color="red">{translate('issue.restricted')}</Tag></>
  return (
    <Editable can={i.canEdit} show={<>{i.summary}{i.refOnly && <Tag>{translate('issue.refOnly')}</Tag>}</>}
      editor={(done) => <TextEditor label={translate('field.summary')} initial={i.summary} done={done} onSave={(v) => save(i, 'summary', i.summary, v)} />} />
  )
}

const hours = (s: number | null | undefined) => (s == null ? null : s / 3600)

export function renderColumn(c: Column, lookups: Lookups | undefined, save: Save): { key: string; title: string; width: number; render: (row: Row) => ReactNode } {
  const formula = c.key === 'formula' ? compile(c.expr ?? '') : null
  const duration = (v: number | null | undefined) => formatDuration(v ?? null)
  const render = (row: Row): ReactNode => {
    const i = row.issue
    const sum = row.totals
    switch (c.key) {
      case 'formula': {
        if (!formula || (!i && !sum)) return ''
        return formula({
          original: hours(sum ? sum.originalEstimate : i?.originalEstimate), remaining: hours(sum ? sum.remainingEstimate : i?.remainingEstimate),
          spent: hours(sum ? sum.timeSpent : i?.timeSpent), count: sum?.count ?? 1, done: sum?.done ?? (i?.statusCategory === 'done' ? 1 : 0),
        })
      }
      case 'sumOriginal': return duration(sum ? sum.originalEstimate : i?.originalEstimate)
      case 'sumRemaining': return duration(sum ? sum.remainingEstimate : i?.remainingEstimate)
      case 'sumSpent': return duration(sum ? sum.timeSpent : i?.timeSpent)
      case 'count': return sum?.count ?? (i ? 1 : '')
      case 'progress': {
        if (!sum) return ''
        const percent = sum.count ? Math.round((sum.done / sum.count) * 100) : 0
        return <><progress max={100} value={percent} /> {percent}%</>
      }
      case 'minDue': return sum?.minDue ?? i?.duedate ?? ''
      case 'maxDue': return sum?.maxDue ?? i?.duedate ?? ''
    }
    if (!i || i.restricted) return ''
    switch (c.key) {
      case 'key': return <Link to="/browse/$key" params={{ key: i.key }}>{i.key}</Link>
      case 'status': return <StatusTag issue={i} />
      case 'assigneeId':
        return <Editable can={i.canEdit} show={i.assigneeName ?? ''} editor={(done) => (
          <UserSelect autoFocus value={i.assigneeId} selectedName={i.assigneeName} onChange={(id) => { save(i, 'assigneeId', i.assigneeId, id); done() }} />
        )} />
      case 'priorityId': {
        const current = lookups?.priorities.find((p) => p.name === i.priorityName)?.id ?? null
        return <Editable can={i.canEdit} show={i.priorityName ?? ''} editor={(done) => (
          <Select autoFocus defaultOpen size="small" aria-label={translate('field.priorityId')} value={current ?? undefined}
            optionList={lookups?.priorities.map((p) => ({ value: p.id, label: p.name })) ?? []}
            onChange={(v) => { save(i, 'priorityId', current, v); done() }} onBlur={done} />
        )} />
      }
      case 'duedate':
        return <Editable can={i.canEdit} show={i.duedate ?? ''} editor={(done) => (
          <TextEditor type="date" label={translate('field.duedate')} initial={i.duedate ?? ''} done={done} onSave={(v) => save(i, 'duedate', i.duedate, v || null)} />
        )} />
      case 'originalEstimate':
      case 'remainingEstimate': {
        const field = c.key
        const value = i[field]
        return <Editable can={i.canEdit} show={duration(value)} editor={(done) => (
          <TextEditor label={translate(`field.${field}`)} initial={formatDuration(value)} done={done}
            onSave={(v) => save(i, field, value, v.trim() === '' ? null : (parseDuration(v) ?? v))} />
        )} />
      }
      case 'timeSpent': return duration(i.timeSpent)
    }
    return ''
  }
  return { key: c.key + (c.title ?? ''), title: columnTitle(c), width: widths[c.key] ?? 110, render }
}
