import { Banner, Button, Checkbox, Input, Modal, Select, Tag } from '@douyinfe/semi-ui-19'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '../i18n'
import { api, ApiError } from '../lib/api'
import { showError, useAction, useLookups, useMe } from '../lib/hooks'
import type { Condition, Definition, Lookups, Named, Transition, Workflow } from '../lib/types'
import type { Group } from './Members'

const leafTypes = ['assignee', 'reporter', 'role', 'group', 'permission', 'subtasks_done']
const validatorTypes = ['field_required', 'comment_required', 'subtasks_done']
const postTypes = ['set_resolution', 'clear_resolution', 'assign_to_current', 'assign_to_reporter', 'unassign']
const permissions = ['browse', 'create', 'edit', 'transition', 'assign', 'delete_content', 'manage_sprints', 'administer']
const screenFields = ['resolutionId', 'comment', 'assigneeId', 'priorityId', 'fixVersionIds', 'affectedVersionIds', 'componentIds', 'labels', 'description', 'environment', 'duedate', 'remainingEstimate']
const validateFields = ['assigneeId', 'priorityId', 'fixVersionIds', 'affectedVersionIds', 'componentIds', 'labels', 'description', 'environment', 'duedate', 'originalEstimate']

/** 條件樹編輯器：群組（全部／任一）可巢狀。 */
function ConditionEditor({ value, onChange }: { value: Condition; onChange: (c?: Condition) => void }) {
  const { t } = useT()
  const roles = useQuery({ queryKey: ['roles'], queryFn: () => api<Named[]>('/roles') }).data
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<Group[]>('/groups') }).data
  const mode = value.all ? 'all' : value.any ? 'any' : null
  if (mode) {
    const children = value[mode]!
    const set = (list: Condition[]) => onChange({ [mode]: list })
    return (
      <div className="condition-group">
        <div className="row">
          <Select aria-label={t('workflow.combine')} size="small" value={mode} style={{ width: 140 }}
            optionList={[{ value: 'all', label: t('workflow.all') }, { value: 'any', label: t('workflow.any') }]}
            onChange={(m) => onChange({ [m as 'all']: children })} />
          <Button size="small" onClick={() => set([...children, { type: 'assignee' }])}>{t('workflow.addCondition')}</Button>
          <Button size="small" onClick={() => set([...children, { any: [{ type: 'assignee' }] }])}>{t('workflow.addGroup')}</Button>
          <Button size="small" theme="borderless" type="danger" onClick={() => onChange(undefined)}>{t('common.remove')}</Button>
        </div>
        {children.map((child, n) => (
          <ConditionEditor key={n} value={child} onChange={(c) => set(c ? children.map((x, i) => (i === n ? c : x)) : children.filter((_, i) => i !== n))} />
        ))}
      </div>
    )
  }
  return (
    <div className="row condition-leaf">
      <Select aria-label={t('workflow.conditionType')} size="small" style={{ width: 180 }} value={value.type}
        optionList={leafTypes.map((x) => ({ value: x, label: t(`workflow.cond.${x}` as 'workflow.cond.role') }))}
        onChange={(type) => onChange({ type: type as string })} />
      {value.type === 'role' && <Select aria-label={t('member.role')} size="small" style={{ width: 160 }} value={value.roleId} optionList={roles?.map((r) => ({ value: r.id, label: r.name }))} onChange={(v) => onChange({ ...value, roleId: v as number })} />}
      {value.type === 'group' && <Select aria-label={t('member.group')} size="small" style={{ width: 160 }} value={value.groupId} optionList={groups?.map((g) => ({ value: g.id, label: g.name }))} onChange={(v) => onChange({ ...value, groupId: v as number })} />}
      {value.type === 'permission' && <Select aria-label={t('workflow.permission')} size="small" style={{ width: 160 }} value={value.permission} optionList={permissions.map((p) => ({ value: p, label: p }))} onChange={(v) => onChange({ ...value, permission: v as string })} />}
      <Button size="small" theme="borderless" type="danger" onClick={() => onChange(undefined)}>×</Button>
    </div>
  )
}

function TransitionModal({ initial, statuses, lookups, onOk, onClose }: { initial: Transition; statuses: Named[]; lookups: Lookups; onOk: (t: Transition) => void; onClose: () => void }) {
  const { t } = useT()
  const [tr, setTr] = useState(initial)
  const set = (change: Partial<Transition>) => setTr((x) => ({ ...x, ...change }))
  const statusOptions = statuses.map((s) => ({ value: s.id, label: s.name }))
  const toggle = <T extends { type: string }>(list: T[] | undefined, type: string, on: boolean, extra: object = {}) =>
    on ? [...(list ?? []), { type, ...extra } as unknown as T] : (list ?? []).filter((x) => x.type !== type)
  return (
    <Modal title={t('workflow.transition')} visible width={720} onCancel={onClose} maskClosable={false} okText={t('common.save')} cancelText={t('common.cancel')}
      okButtonProps={{ disabled: !tr.name.trim() || !tr.to }} onOk={() => onOk(tr)}>
      <div className="stack" style={{ maxHeight: '65vh', overflowY: 'auto', paddingRight: 8 }}>
        <label className="form-item"><span>{t('field.name')}</span><Input aria-label={t('field.name')} value={tr.name} onChange={(name) => set({ name })} /></label>
        <label className="form-item"><span>{t('workflow.from')}</span>
          <Select aria-label={t('workflow.from')} multiple style={{ width: '100%' }} placeholder={t('workflow.global')} value={tr.from} optionList={statusOptions} onChange={(v) => set({ from: v as number[] })} />
        </label>
        <label className="form-item"><span>{t('workflow.to')}</span>
          <Select aria-label={t('workflow.to')} style={{ width: '100%' }} value={tr.to || undefined} optionList={statusOptions} onChange={(v) => set({ to: v as number })} />
        </label>
        <div className="form-item"><span>{t('workflow.condition')}</span>
          {tr.condition
            ? <ConditionEditor value={tr.condition} onChange={(condition) => set({ condition })} />
            : <div><Button size="small" onClick={() => set({ condition: { all: [{ type: 'assignee' }] } })}>{t('workflow.addCondition')}</Button></div>}
        </div>
        <label className="form-item"><span>{t('workflow.screen')}</span>
          <Select aria-label={t('workflow.screen')} multiple style={{ width: '100%' }} value={tr.screen?.map((f) => f.field) ?? []}
            optionList={[...screenFields, ...lookups.customFields.map((f) => `cf_${f.id}`)].map((f) => ({ value: f, label: f === 'resolutionId' ? t('field.resolution') : f.startsWith('cf_') ? (lookups.customFields.find((c) => `cf_${c.id}` === f)?.name ?? f) : t(`field.${f}` as 'field.labels') }))}
            onChange={(v) => set({ screen: (v as string[]).map((field) => tr.screen?.find((f) => f.field === field) ?? { field }) })} />
        </label>
        {tr.screen?.map((f) => (
          <Checkbox key={f.field} checked={!!f.required} onChange={(e) => set({ screen: tr.screen!.map((x) => (x.field === f.field ? { ...x, required: !!e.target.checked } : x)) })}>
            {t('settings.required')}：{f.field}
          </Checkbox>
        ))}
        <div className="form-item"><span>{t('workflow.validators')}</span>
          {validatorTypes.map((type) => {
            const current = tr.validators?.find((v) => v.type === type)
            return (
              <div className="row" key={type}>
                <Checkbox checked={!!current} onChange={(e) => set({ validators: toggle(tr.validators, type, !!e.target.checked, type === 'field_required' ? { field: 'assigneeId' } : {}) })}>{t(`workflow.val.${type}` as 'workflow.val.comment_required')}</Checkbox>
                {current && type === 'field_required' && <Select aria-label={t('settings.field')} size="small" style={{ width: 180 }} value={current.field}
                  optionList={validateFields.map((f) => ({ value: f, label: t(`field.${f}` as 'field.labels') }))}
                  onChange={(field) => set({ validators: tr.validators!.map((v) => (v.type === type ? { ...v, field: field as string } : v)) })} />}
              </div>
            )
          })}
        </div>
        <div className="form-item"><span>{t('workflow.postFunctions')}</span>
          {postTypes.map((type) => {
            const current = tr.postFunctions?.find((p) => p.type === type)
            return (
              <div className="row" key={type}>
                <Checkbox checked={!!current} onChange={(e) => set({ postFunctions: toggle(tr.postFunctions, type, !!e.target.checked, type === 'set_resolution' ? { resolutionId: lookups.resolutions[0]?.id } : {}) })}>{t(`workflow.post.${type}` as 'workflow.post.unassign')}</Checkbox>
                {current && type === 'set_resolution' && <Select aria-label={t('field.resolution')} size="small" style={{ width: 180 }} value={current.resolutionId}
                  optionList={lookups.resolutions.map((r) => ({ value: r.id, label: r.name }))}
                  onChange={(resolutionId) => set({ postFunctions: tr.postFunctions!.map((p) => (p.type === type ? { ...p, resolutionId: resolutionId as number } : p)) })} />}
              </div>
            )
          })}
        </div>
        {tr.evidence && <p className="muted">{t('workflow.evidence')}：{tr.evidence}</p>}
        {tr.unverified && <Checkbox onChange={(e) => e.target.checked && set({ unverified: false })}>{t('workflow.confirm')}</Checkbox>}
      </div>
    </Modal>
  )
}

interface Migration { statuses: { id: number; name: string; count: number }[]; targets: number[] }

function Editor({ workflow, lookups }: { workflow: Workflow; lookups: Lookups }) {
  const { t } = useT()
  const act = useAction()
  const queries = useQueryClient()
  const [def, setDef] = useState<Definition>(workflow.draft ?? workflow.definition)
  const [dirty, setDirty] = useState(false)
  const [editing, setEditing] = useState<{ index: number; value: Transition }>()
  const [migration, setMigration] = useState<Migration>()
  const [mapping, setMapping] = useState<Record<string, number>>({})
  const change = (next: Partial<Definition>) => { setDef((d) => ({ ...d, ...next })); setDirty(true) }
  const inFlow = lookups.statuses.filter((s) => def.statuses.includes(s.id))
  const name = (id: number) => lookups.statuses.find((s) => s.id === id)?.name ?? `#${id}`
  const hasHQ = lookups.statuses.some((s) => s.hqId)
  const path = `/admin/workflows/${workflow.id}`

  const save = async () => {
    if (await act(() => api(`${path}/draft`, { method: 'PUT', body: def }), ['workflows'])) setDirty(false)
  }
  const publish = async () => {
    try {
      if (dirty) await api(`${path}/draft`, { method: 'PUT', body: def })
      await api(`${path}/publish`, { body: { mapping } })
      setMigration(undefined)
      setDirty(false)
      await queries.invalidateQueries()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'migration_required') setMigration((e.body as { data: Migration }).data)
      else showError(e)
    }
  }

  return (
    <div className="card">
      <div className="card-head">
        <h3>{workflow.name} {(workflow.draft || dirty) && <Tag color="orange">{t('workflow.draft')}</Tag>}</h3>
        <div className="row">
          <Button disabled={!dirty} onClick={save}>{t('workflow.saveDraft')}</Button>
          <Button theme="solid" disabled={!dirty && !workflow.draft} onClick={publish}>{t('workflow.publish')}</Button>
          {workflow.draft && <Button type="danger" onClick={async () => { if (await act(() => api(`${path}/draft`, { method: 'DELETE' }), ['workflows'])) { setDef(workflow.definition); setDirty(false) } }}>{t('workflow.discard')}</Button>}
        </div>
      </div>
      {(def.unverifiedStatuses?.length ?? 0) > 0 && (
        <Banner type="warning" closeIcon={null} description={
          <div className="row">{t('workflow.unverifiedStatuses')}：{def.unverifiedStatuses!.map((s) => (
            <Button key={s} size="small" onClick={() => change({ unverifiedStatuses: def.unverifiedStatuses!.filter((x) => x !== s) })}>{name(s)} ✓ {t('workflow.confirm')}</Button>
          ))}</div>
        } />
      )}
      <div className="form-item"><span>{t('workflow.statuses')}</span>
        <div className="row">
          {lookups.statuses.map((s) => (
            <span key={s.id} className="row">
              <Checkbox checked={def.statuses.includes(s.id)} onChange={(e) => change({ statuses: e.target.checked ? [...def.statuses, s.id] : def.statuses.filter((x) => x !== s.id) })}>{s.name}</Checkbox>
              {hasHQ && !s.hqId && def.statuses.includes(s.id) && <Tag color="amber">{t('workflow.noHQ')}</Tag>}
            </span>
          ))}
        </div>
      </div>
      <label className="form-item" style={{ maxWidth: 240, margin: '12px 0' }}><span>{t('workflow.initial')}</span>
        <Select aria-label={t('workflow.initial')} value={def.initial} optionList={inFlow.map((s) => ({ value: s.id, label: s.name }))} onChange={(v) => change({ initial: v as number })} />
      </label>
      <table className="grid">
        <thead><tr><th>{t('workflow.transition')}</th><th>{t('workflow.from')}</th><th>{t('workflow.to')}</th><th>{t('workflow.rules')}</th><th /></tr></thead>
        <tbody>
          {def.transitions.map((tr, index) => (
            <tr key={tr.id}>
              <td>{tr.name} {tr.unverified && <Tag color="orange">{t('workflow.unverified')}</Tag>}</td>
              <td>{tr.from?.length ? tr.from.map(name).join('、') : t('workflow.global')}</td>
              <td>{name(tr.to)}</td>
              <td className="muted">{[tr.condition && t('workflow.condition'), tr.validators?.length && t('workflow.validators'), tr.screen?.length && t('workflow.screen'), tr.postFunctions?.length && t('workflow.postFunctions')].filter(Boolean).join('、')}</td>
              <td className="row">
                <Button size="small" onClick={() => setEditing({ index, value: { ...tr, from: tr.from ?? [] } })}>{t('issue.edit')}</Button>
                <Button size="small" type="danger" theme="borderless" onClick={() => change({ transitions: def.transitions.filter((_, i) => i !== index) })}>{t('common.remove')}</Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <Button style={{ marginTop: 12 }} onClick={() => setEditing({ index: def.transitions.length, value: { id: `t${Date.now()}`, name: '', from: [], to: 0 } })}>{t('workflow.addTransition')}</Button>
      {editing && <TransitionModal initial={editing.value} statuses={inFlow} lookups={lookups} onClose={() => setEditing(undefined)} onOk={(value) => {
        const next = [...def.transitions]
        next[editing.index] = value
        change({ transitions: next })
        setEditing(undefined)
      }} />}
      {migration && (
        <Modal title={t('workflow.migration')} visible onCancel={() => setMigration(undefined)} onOk={publish} okText={t('workflow.publish')} cancelText={t('common.cancel')}>
          <p>{t('workflow.migrationHint')}</p>
          {migration.statuses.map((s) => (
            <div key={s.id} className="row" style={{ marginBottom: 8 }}>
              <span>{s.name}（{s.count}）→</span>
              <Select aria-label={`${t('workflow.migration')} ${s.name}`} style={{ width: 180 }} value={mapping[s.id]}
                optionList={migration.targets.map((id) => ({ value: id, label: name(id) }))} onChange={(v) => setMapping((m) => ({ ...m, [s.id]: v as number }))} />
            </div>
          ))}
        </Modal>
      )}
    </div>
  )
}

export default function Workflows() {
  const { t } = useT()
  const act = useAction()
  const me = useMe().data
  const lookups = useLookups().data
  const workflows = useQuery({ queryKey: ['workflows'], queryFn: () => api<Workflow[]>('/workflows') })
  const [selected, setSelected] = useState<number>()
  const [name, setName] = useState('')
  const [status, setStatus] = useState({ name: '', category: 'doing' })
  if (!me?.isAdmin) return <div className="card">{t('error.forbidden')}</div>
  const current = workflows.data?.find((w) => w.id === selected) ?? workflows.data?.[0]
  return (
    <>
      <div className="card">
        <h3>{t('nav.workflows')}</h3>
        <div className="row">
          <Select aria-label={t('nav.workflows')} style={{ width: 240 }} value={current?.id} optionList={workflows.data?.map((w) => ({ value: w.id, label: w.name }))} onChange={(v) => setSelected(v as number)} />
          <Input aria-label={t('workflow.newName')} placeholder={t('workflow.newName')} style={{ width: 200 }} value={name} onChange={setName} />
          <Button onClick={async () => {
            if (await act(async () => setSelected((await api<{ id: number }>('/admin/workflows', { body: { name, copyFrom: current?.id ?? 0 } })).id), ['workflows'])) setName('')
          }}>{t('workflow.copy')}</Button>
        </div>
        <div className="row" style={{ marginTop: 12 }}>
          <Input aria-label={t('workflow.newStatus')} placeholder={t('workflow.newStatus')} style={{ width: 200 }} value={status.name} onChange={(v) => setStatus({ ...status, name: v })} />
          <Select aria-label={t('workflow.category')} style={{ width: 140 }} value={status.category} optionList={['todo', 'doing', 'done'].map((c) => ({ value: c, label: t(`category.${c}` as 'category.todo') }))} onChange={(v) => setStatus({ ...status, category: v as string })} />
          <Button onClick={async () => { if (await act(() => api('/admin/statuses', { body: status }), ['lookups'])) setStatus({ name: '', category: 'doing' }) }}>{t('workflow.addStatus')}</Button>
        </div>
      </div>
      {current && lookups && <Editor key={current.id} workflow={current} lookups={lookups} />}
    </>
  )
}
