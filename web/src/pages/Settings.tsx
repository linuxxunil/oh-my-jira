import { Button, Checkbox, Input, Select, TextArea } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { fieldLabel } from '../components/FieldInput'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { useAction, useLookups, useMe, useProjectConfig, useProjects } from '../lib/hooks'
import type { ScreenField, Workflow } from '../lib/types'

const systemFields = ['summary', 'description', 'environment', 'priorityId', 'assigneeId', 'reporterId', 'labels', 'componentIds',
  'fixVersionIds', 'affectedVersionIds', 'duedate', 'originalEstimate', 'remainingEstimate', 'epicId', 'parentLinkId']
const fieldTypes = ['text', 'textarea', 'number', 'date', 'select', 'multiselect', 'cascade', 'user', 'labels', 'version']

function Screens({ projectKey }: { projectKey: string }) {
  const { t } = useT()
  const act = useAction()
  const config = useProjectConfig(projectKey).data
  const lookups = useLookups().data
  const [typeId, setType] = useState(0)
  const [kind, setKind] = useState('create')
  const [draft, setDraft] = useState<ScreenField[]>()
  const screen = useQuery({ queryKey: ['screen', projectKey, typeId, kind], queryFn: () => api<ScreenField[]>(`/projects/${projectKey}/screens?kind=${kind}&typeId=${typeId}`) })
  const fields = draft ?? screen.data ?? []
  const all = [...systemFields, ...(lookups?.customFields.map((f) => `cf_${f.id}`) ?? [])]
  const toggle = (field: string, on: boolean) => setDraft(on ? [...fields, { field, required: false }] : fields.filter((f) => f.field !== field))
  return (
    <div className="card">
      <h3>{t('settings.screens')}</h3>
      <div className="row" style={{ marginBottom: 12 }}>
        <Select aria-label={t('field.type')} style={{ width: 200 }} value={typeId} onChange={(v) => { setType(v as number); setDraft(undefined) }}
          optionList={[{ value: 0, label: t('settings.allTypes') }, ...(config?.types.map((x) => ({ value: x.id, label: x.name })) ?? [])]} />
        <Select aria-label={t('settings.screenKind')} style={{ width: 140 }} value={kind} onChange={(v) => { setKind(v as string); setDraft(undefined) }}
          optionList={['create', 'edit'].map((k) => ({ value: k, label: t(`settings.kind.${k}` as 'settings.kind.create') }))} />
        <Button theme="solid" disabled={!draft} onClick={async () => {
          if (await act(() => api(`/projects/${projectKey}/screens`, { method: 'PUT', body: { typeId: typeId || null, kind, fields: draft } }), ['screen', projectKey])) setDraft(undefined)
        }}>{t('common.save')}</Button>
      </div>
      <table className="grid">
        <thead><tr><th>{t('settings.field')}</th><th>{t('settings.shown')}</th><th>{t('settings.required')}</th></tr></thead>
        <tbody>
          {all.map((name) => {
            const item = fields.find((f) => f.field === name)
            return (
              <tr key={name}>
                <td>{fieldLabel(name, lookups)}</td>
                <td><Checkbox aria-label={name} checked={!!item} disabled={name === 'summary'} onChange={(e) => toggle(name, !!e.target.checked)} /></td>
                <td><Checkbox aria-label={`${name} required`} checked={!!item?.required} disabled={!item || name === 'summary'} onChange={(e) => setDraft(fields.map((f) => (f.field === name ? { ...f, required: !!e.target.checked } : f)))} /></td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

function CustomFields() {
  const { t } = useT()
  const act = useAction()
  const lookups = useLookups().data
  const [form, setForm] = useState({ name: '', type: 'text', options: '' })
  const needsOptions = ['select', 'multiselect', 'cascade'].includes(form.type)
  // 每行一個選項；串接選單寫成「父: 子1, 子2」
  const options = () => form.options.split('\n').map((l) => l.trim()).filter(Boolean).map((line) => {
    if (form.type !== 'cascade') return { value: line }
    const [value, children = ''] = line.split(':')
    return { value: value.trim(), children: children.split(',').map((c) => c.trim()).filter(Boolean) }
  })
  return (
    <div className="card">
      <h3>{t('settings.customFields')}</h3>
      <table className="grid">
        <tbody>{lookups?.customFields.map((f) => <tr key={f.id}><td>{f.name}</td><td>{f.type}</td><td>{f.options.map((o) => o.value).join(', ')}</td></tr>)}</tbody>
      </table>
      <div className="row" style={{ marginTop: 12, alignItems: 'flex-start' }}>
        <Input aria-label={t('field.name')} placeholder={t('field.name')} style={{ width: 200 }} value={form.name} onChange={(name) => setForm({ ...form, name })} />
        <Select aria-label={t('settings.fieldType')} style={{ width: 160 }} value={form.type} onChange={(v) => setForm({ ...form, type: v as string })} optionList={fieldTypes.map((x) => ({ value: x, label: x }))} />
        {needsOptions && <TextArea aria-label={t('settings.options')} placeholder={t('settings.options')} style={{ width: 280 }} rows={3} value={form.options} onChange={(v) => setForm({ ...form, options: v })} />}
        <Button onClick={async () => { if (await act(() => api('/admin/custom-fields', { body: { name: form.name, type: form.type, options: options() } }), ['lookups'])) setForm({ name: '', type: 'text', options: '' }) }}>{t('common.add')}</Button>
      </div>
    </div>
  )
}

function WorkflowScheme({ projectKey }: { projectKey: string }) {
  const { t } = useT()
  const act = useAction()
  const config = useProjectConfig(projectKey).data
  const workflows = useQuery({ queryKey: ['workflows'], queryFn: () => api<Workflow[]>('/workflows') }).data
  const schemes = useQuery({ queryKey: ['schemes', projectKey], queryFn: () => api<{ typeId: number | null; workflowId: number }[]>(`/projects/${projectKey}/workflows`) }).data
  const rows = [{ id: null as number | null, name: t('settings.allTypes') }, ...(config?.types ?? [])]
  return (
    <div className="card">
      <h3>{t('nav.workflows')}</h3>
      <table className="grid">
        <tbody>
          {rows.map((row) => (
            <tr key={row.id ?? 0}>
              <td>{row.name}</td>
              <td>
                <Select aria-label={`${t('nav.workflows')} ${row.name}`} style={{ width: 240 }} value={schemes?.find((s) => s.typeId === row.id)?.workflowId ?? 0}
                  optionList={[{ value: 0, label: t('settings.inherit') }, ...(workflows?.map((w) => ({ value: w.id, label: w.name })) ?? [])]}
                  onChange={(v) => act(() => api(`/projects/${projectKey}/workflows`, { method: 'PUT', body: { typeId: row.id, workflowId: v } }), ['schemes', projectKey], ['issue'])} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export default function Settings() {
  const { t } = useT()
  const { key } = useParams({ strict: false }) as { key: string }
  const act = useAction()
  const me = useMe().data
  const config = useProjectConfig(key).data
  const canAdmin = useProjects().data?.find((p) => p.key === key)?.permissions.includes('administer')
  const [component, setComponent] = useState('')
  const [version, setVersion] = useState({ name: '', releaseDate: '' })
  if (!canAdmin) return <div className="card">{t('error.forbidden')}</div>
  return (
    <>
      <div className="card">
        <h3>{t('field.componentIds')}</h3>
        <table className="grid"><tbody>{config?.components.map((c) => <tr key={c.id}><td>{c.name}</td></tr>)}</tbody></table>
        <div className="row" style={{ marginTop: 12 }}>
          <Input aria-label={t('settings.componentName')} placeholder={t('settings.componentName')} style={{ width: 240 }} value={component} onChange={setComponent} />
          <Button onClick={async () => { if (await act(() => api(`/projects/${key}/components`, { body: { name: component } }), ['config', key])) setComponent('') }}>{t('common.add')}</Button>
        </div>
      </div>
      <div className="card">
        <h3>{t('settings.versions')}</h3>
        <table className="grid"><tbody>{config?.versions.map((v) => <tr key={v.id}><td>{v.name}</td><td>{v.releaseDate}</td></tr>)}</tbody></table>
        <div className="row" style={{ marginTop: 12 }}>
          <Input aria-label={t('settings.versionName')} placeholder={t('settings.versionName')} style={{ width: 240 }} value={version.name} onChange={(name) => setVersion({ ...version, name })} />
          <Input aria-label={t('settings.releaseDate')} type="date" style={{ width: 180 }} value={version.releaseDate} onChange={(releaseDate) => setVersion({ ...version, releaseDate })} />
          <Button onClick={async () => { if (await act(() => api(`/projects/${key}/versions`, { body: version }), ['config', key])) setVersion({ name: '', releaseDate: '' }) }}>{t('common.add')}</Button>
        </div>
      </div>
      <WorkflowScheme projectKey={key} />
      <Screens projectKey={key} />
      {me?.isAdmin && <CustomFields />}
    </>
  )
}
