import { Button, Checkbox, Input, InputNumber, Modal, Select, Switch, TextArea } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { IssuePicker, type PickedIssue } from '../../components/IssuePicker'
import { UserSelect } from '../../components/UserSelect'
import { useT } from '../../i18n'
import { api } from '../../lib/api'
import { compile, variables } from '../../lib/formula'
import { formatTime, useAction, useLookups } from '../../lib/hooks'
import type { Group } from '../Members'
import type { Grant, StructureInfo } from '../Structures'
import { columnKeys, columnTitle } from './columns'
import type { Column, Config, Generator, GeneratorKind } from './types'

export function AddIssueDialog({ onAdd, onClose }: { onAdd: (key: string) => void; onClose: () => void }) {
  const { t } = useT()
  const [picked, setPicked] = useState<PickedIssue>()
  return (
    <Modal title={t('structure.addIssue')} visible onCancel={onClose} okText={t('common.add')} cancelText={t('common.cancel')}
      okButtonProps={{ disabled: !picked }} onOk={() => { onAdd(picked!.key); onClose() }}>
      <div data-testid="add-issue"><IssuePicker label={t('structure.addIssue')} value={picked?.id} onChange={(_, i) => setPicked(i)} /></div>
    </Modal>
  )
}

export function FolderDialog({ initial, onSave, onClose }: { initial: string; onSave: (title: string) => void; onClose: () => void }) {
  const { t } = useT()
  const [title, setTitle] = useState(initial)
  const save = () => { if (title.trim()) { onSave(title); onClose() } }
  return (
    <Modal title={t('structure.folder')} visible onCancel={onClose} onOk={save} okText={t('common.save')} cancelText={t('common.cancel')} okButtonProps={{ disabled: !title.trim() }}>
      <Input autoFocus aria-label={t('structure.folderName')} placeholder={t('structure.folderName')} value={title} onChange={setTitle} onEnterPress={save} />
    </Modal>
  )
}

const groupFields = ['status', 'assignee', 'priority', 'type', 'project']
const sortFields = ['key', 'summary', 'priority', 'status', 'assignee', 'duedate', 'updated', 'created']

export function GeneratorDialog({ kind, initial, onSave, onClose }: { kind: GeneratorKind; initial?: Config; onSave: (c: Config) => Promise<boolean>; onClose: () => void }) {
  const { t } = useT()
  const links = useLookups().data?.linkTypes ?? []
  const [config, setConfig] = useState<Config>(initial ?? {
    jql: '', relations: ['subtask', 'epic', 'parentLink'], depth: 10, field: kind === 'group' ? 'status' : 'key', desc: false,
  })
  const relations = [...['subtask', 'epic', 'parentLink'].map((r) => ({ value: r, label: t(`relation.${r}` as 'relation.epic') })),
    ...links.map((l) => ({ value: `link:${l.id}`, label: `${l.name}（${l.outward}）` }))]
  const body: Config = kind === 'insert' || kind === 'filter' ? { jql: config.jql }
    : kind === 'extend' ? { relations: config.relations, depth: config.depth }
    : kind === 'group' ? { field: config.field } : { field: config.field, desc: config.desc }
  return (
    <Modal title={t(`generator.${kind}`)} visible onCancel={onClose} okText={t('common.save')} cancelText={t('common.cancel')}
      onOk={async () => { if (await onSave(body)) onClose() }}>
      <div className="stack">
        <p className="muted">{t(`generator.${kind}Hint`)}</p>
        {(kind === 'insert' || kind === 'filter') && <TextArea aria-label="JQL" autosize rows={2} value={config.jql} onChange={(jql) => setConfig({ ...config, jql })} />}
        {kind === 'extend' && <>
          <Select multiple aria-label={t('generator.relations')} style={{ width: '100%' }} value={config.relations} optionList={relations}
            onChange={(v) => setConfig({ ...config, relations: v as string[] })} />
          <label className="row">{t('generator.depth')}<InputNumber min={1} max={20} value={config.depth} onNumberChange={(depth) => setConfig({ ...config, depth })} /></label>
        </>}
        {(kind === 'group' || kind === 'sort') && <Select aria-label={t('generator.field')} style={{ width: '100%' }} value={config.field}
          optionList={(kind === 'group' ? groupFields : sortFields).map((f) => ({ value: f, label: t(`generator.by.${f}` as 'generator.by.key') }))}
          onChange={(v) => setConfig({ ...config, field: v as string })} />}
        {kind === 'sort' && <label className="row"><Switch checked={config.desc} onChange={(desc) => setConfig({ ...config, desc })} />{t('generator.desc')}</label>}
      </div>
    </Modal>
  )
}

export function GeneratorList({ generators, nameOf, onEdit, onRemove }: { generators: Generator[]; nameOf: (node: number | null) => string; onEdit: (g: Generator) => void; onRemove: (g: Generator) => void }) {
  const { t } = useT()
  const links = useLookups().data?.linkTypes ?? []
  if (!generators.length) return null
  return (
    <div className="row" aria-label={t('structure.generators')}>
      {generators.map((g) => (
        <span key={g.id} className="chip">
          <button onClick={() => onEdit(g)}>
            {t(`generator.${g.kind}`)}：{g.config.jql ?? g.config.relations?.map((r) => (r.startsWith('link:') ? links.find((l) => `link:${l.id}` === r)?.name ?? r : t(`relation.${r}` as 'relation.epic'))).join('、') ?? (g.config.field && t(`generator.by.${g.config.field}` as 'generator.by.key'))} · {nameOf(g.parentId)}
          </button>
          <button aria-label={`${t('common.remove')} ${t(`generator.${g.kind}`)}`} onClick={() => onRemove(g)}>×</button>
        </span>
      ))}
    </div>
  )
}

interface View { id: number; ownerId: number; name: string; columns: Column[]; shared: boolean }

export function ColumnsDialog({ columns, userId, onChange, onClose }: { columns: Column[]; userId: number; onChange: (c: Column[]) => void; onClose: () => void }) {
  const { t } = useT()
  const act = useAction()
  const views = useQuery({ queryKey: ['structure-views'], queryFn: () => api<View[]>('/structure-views') }).data ?? []
  const [formula, setFormula] = useState({ title: '', expr: '' })
  const [name, setName] = useState('')
  const [shared, setShared] = useState(false)
  const has = (key: string) => columns.some((c) => c.key === key)
  return (
    <Modal title={t('structure.columns')} visible onCancel={onClose} footer={<Button onClick={onClose}>{t('common.close')}</Button>}>
      <div className="stack">
        <div className="row">
          {columnKeys.map((key) => (
            <Checkbox key={key} checked={has(key)} onChange={() => onChange(has(key) ? columns.filter((c) => c.key !== key) : [...columns, { key }])}>{columnTitle({ key })}</Checkbox>
          ))}
        </div>
        {columns.filter((c) => c.key === 'formula').map((c, i) => (
          <div className="row" key={i}><code>{c.title} = {c.expr}</code><Button size="small" theme="borderless" onClick={() => onChange(columns.filter((x) => x !== c))}>{t('common.remove')}</Button></div>
        ))}
        <div className="row">
          <Input aria-label={t('structure.formulaName')} placeholder={t('structure.formulaName')} style={{ width: 130 }} value={formula.title} onChange={(title) => setFormula({ ...formula, title })} />
          <Input aria-label={t('structure.formula')} placeholder="original - remaining" style={{ width: 220 }} value={formula.expr} onChange={(expr) => setFormula({ ...formula, expr })} />
          <Button disabled={!formula.title || !compile(formula.expr)} onClick={() => { onChange([...columns, { key: 'formula', ...formula }]); setFormula({ title: '', expr: '' }) }}>{t('common.add')}</Button>
        </div>
        <p className="muted">{t('structure.formulaHint', { names: variables.join('、') })}</p>
        <h4>{t('structure.views')}</h4>
        {views.map((v) => (
          <div className="row" key={v.id}>
            <Button theme="borderless" onClick={() => onChange(v.columns)}>{v.name}</Button>
            {v.ownerId === userId && <Button size="small" theme="borderless" type="danger" aria-label={`${t('common.remove')} ${v.name}`} onClick={() => act(() => api(`/structure-views/${v.id}`, { method: 'DELETE' }), ['structure-views'])}>×</Button>}
          </div>
        ))}
        <div className="row">
          <Input aria-label={t('structure.viewName')} placeholder={t('structure.viewName')} style={{ width: 180 }} value={name} onChange={setName} />
          <Checkbox checked={shared} onChange={(e) => setShared(!!e.target.checked)}>{t('search.shareAll')}</Checkbox>
          <Button disabled={!name.trim() || !columns.length} onClick={() => act(() => api('/structure-views', { body: { name: name.trim(), columns, shared } }), ['structure-views'])}>{t('structure.saveView')}</Button>
        </div>
      </div>
    </Modal>
  )
}

export function SettingsDialog({ structure, onClose, onRemoved }: { structure: StructureInfo; onClose: () => void; onRemoved: () => void }) {
  const { t } = useT()
  const act = useAction()
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<Group[]>('/groups') }).data ?? []
  const [form, setForm] = useState({ name: structure.name, description: structure.description, everyoneLevel: structure.everyoneLevel, grants: structure.grants })
  const levels = ['view', 'edit', 'admin'].map((l) => ({ value: l, label: t(`level.${l}` as 'level.view') }))
  const update = (at: number, change: Partial<Grant>) => setForm({ ...form, grants: form.grants.map((g, i) => (i === at ? { ...g, ...change } : g)) })
  const save = async () => {
    const grants = form.grants.filter((g) => g.userId || g.groupId)
    if (await act(() => api(`/structures/${structure.id}`, { method: 'PUT', body: { ...form, grants } }), ['structure', String(structure.id)], ['structures'])) onClose()
  }
  return (
    <Modal title={t('structure.settings')} visible width={640} onCancel={onClose} onOk={save} okText={t('common.save')} cancelText={t('common.cancel')}>
      <div className="stack">
        <Input aria-label={t('structure.name')} value={form.name} onChange={(name) => setForm({ ...form, name })} />
        <Input aria-label={t('field.description')} placeholder={t('field.description')} value={form.description} onChange={(description) => setForm({ ...form, description })} />
        <label className="row">{t('structure.everyone')}
          <Select style={{ width: 160 }} value={form.everyoneLevel} optionList={[{ value: 'none', label: t('level.none') }, ...levels.slice(0, 2)]}
            onChange={(v) => setForm({ ...form, everyoneLevel: v as string })} />
        </label>
        {form.grants.map((g, i) => (
          <div className="row" key={i}>
            {g.groupId !== null
              ? <Select style={{ width: 240 }} placeholder={t('search.shareGroups')} value={g.groupId || undefined} optionList={groups.map((x) => ({ value: x.id, label: x.name }))} onChange={(v) => update(i, { groupId: v as number })} />
              : <div style={{ width: 240 }}><UserSelect testId={`grant-${i}`} value={g.userId || null} onChange={(id) => update(i, { userId: id ?? 0 })} /></div>}
            <Select style={{ width: 120 }} value={g.level} optionList={levels} onChange={(v) => update(i, { level: v as Grant['level'] })} />
            <Button theme="borderless" type="danger" onClick={() => setForm({ ...form, grants: form.grants.filter((_, x) => x !== i) })}>{t('common.remove')}</Button>
          </div>
        ))}
        <div className="row">
          <Button onClick={() => setForm({ ...form, grants: [...form.grants, { userId: 0, groupId: null, level: 'view' }] })}>{t('structure.grantUser')}</Button>
          <Button onClick={() => setForm({ ...form, grants: [...form.grants, { userId: null, groupId: 0, level: 'view' }] })}>{t('structure.grantGroup')}</Button>
          <Button type="danger" onClick={() => Modal.confirm({
            title: t('structure.delete', { name: structure.name }), okText: t('common.remove'), cancelText: t('common.cancel'),
            onOk: async () => { if (await act(() => api(`/structures/${structure.id}`, { method: 'DELETE' }), ['structures'])) onRemoved() },
          })}>{t('structure.deleteButton')}</Button>
        </div>
      </div>
    </Modal>
  )
}

export function HistoryDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const { t } = useT()
  const history = useQuery({ queryKey: ['structure-history', id], queryFn: () => api<{ id: number; actor: string; at: string; op: string; summary: string; undone: boolean }[]>(`/structures/${id}/history`), staleTime: 0 })
  return (
    <Modal title={t('structure.history')} visible width={640} onCancel={onClose} footer={<Button onClick={onClose}>{t('common.close')}</Button>}>
      <ul className="plain" style={{ maxHeight: '60vh', overflow: 'auto' }}>
        {history.data?.map((h) => (
          <li key={h.id} style={h.undone ? { textDecoration: 'line-through' } : undefined}>
            <span className="muted">{formatTime(h.at)} {h.actor}</span> {t(`structure.op.${h.op}` as 'structure.op.add')} {h.summary}
          </li>
        ))}
      </ul>
    </Modal>
  )
}
