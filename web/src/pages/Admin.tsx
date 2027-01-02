import { Button, Input, Select, Switch, Tag } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { UserSelect } from '../components/UserSelect'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { formatTime, useAction, useMe } from '../lib/hooks'
import type { User } from '../lib/types'
import type { Group } from './Members'

function HQName({ user }: { user: User }) {
  const { t } = useT()
  const act = useAction()
  const [value, setValue] = useState(user.hqUsername ?? '')
  return (
    <Input size="small" aria-label={`${t('admin.hqUsername')} ${user.username}`} value={value} onChange={setValue} style={{ width: 160 }}
      onBlur={() => {
        if (value.trim() && value !== user.hqUsername) act(() => api(`/admin/users/${user.id}/hq-mapping`, { body: { hqUsername: value } }), ['admin-users'])
      }} />
  )
}

function SearchIndex() {
  const { t } = useT()
  const act = useAction()
  const status = useQuery({
    queryKey: ['search-status'],
    queryFn: () => api<{ available: boolean; issues: number; documents: number; pending: number; rebuilding: boolean; lastCheck: string }>('/admin/search'),
    refetchInterval: 5_000,
  }).data
  return (
    <div className="card">
      <h3>{t('admin.search')}</h3>
      {status && (
        <p>
          {status.available ? t('admin.searchStatus', { documents: status.documents, issues: status.issues, pending: status.pending }) : t('error.search_unavailable')}
          {status.lastCheck && <span className="muted"> · {t('admin.lastCheck')} {status.lastCheck}</span>}
        </p>
      )}
      <Button loading={status?.rebuilding} onClick={() => act(() => api('/admin/search/rebuild', { method: 'POST' }), ['search-status'])}>{t('admin.rebuild')}</Button>
    </div>
  )
}

function Backup() {
  const { t } = useT()
  const status = useQuery({ queryKey: ['backup-status'], queryFn: () => api<{ expected: boolean; lastSuccess: string | null; overdue: boolean }>('/admin/backup'), refetchInterval: 60_000 }).data
  if (!status) return null
  return (
    <div className="card">
      <h3>{t('admin.backup')}</h3>
      {!status.expected && <p className="muted">{t('admin.backupOff')}</p>}
      {status.expected && (
        <p role={status.overdue ? 'alert' : undefined} className={status.overdue ? 'required' : undefined}>
          {t('admin.backupLast', { time: status.lastSuccess ? formatTime(status.lastSuccess) : t('common.none') })}
          {status.overdue && ` · ${t('admin.backupOverdue')}`}
        </p>
      )}
    </div>
  )
}

interface ImportRun {
  id: number; mode: 'preview' | 'import' | 'merge' | 'workflow' | 'push_preview' | 'push'; projects: string[]; jql: string; status: string; createdAt: string; error: string
  summary: { counts?: Record<string, { ok: number; unchanged: number; skipped: number; failed: number; conflict?: number }>; preview?: { issues: number; attachments: number; attachmentBytes: number } }
}
interface ImportItem { kind: string; key: string; outcome: string; reason: string }

function ImportItems({ run }: { run: ImportRun }) {
  const { t } = useT()
  const items = useQuery({ queryKey: ['import-items', run.id, run.status], queryFn: () => api<ImportItem[]>(`/admin/imports/${run.id}`) }).data
  const known = ['restricted', 'now_restricted', 'local_changes', 'moved', 'structure_manual', 'op_unverified', 'writeback_off', 'project_writeback_off', 'hq_invisible', 'create_unconfirmed', 'create_duplicate']
  const reason = (r: string) => {
    if (known.includes(r)) return t(`import.reason.${r}` as 'import.reason.restricted')
    return r.startsWith('remote_changed:') ? `${t('import.reason.remote_changed')}：${r.slice(15)}` : r
  }
  return (
    <table className="grid">
      <tbody>{items?.map((i, n) => <tr key={n}><td>{i.key}</td><td>{t(`import.kind.${i.kind}` as 'import.kind.issue')}</td><td>{t(`import.outcome.${i.outcome}` as 'import.outcome.done')}</td><td>{reason(i.reason)}</td></tr>)}</tbody>
    </table>
  )
}

function Imports() {
  const { t } = useT()
  const act = useAction()
  const [projects, setProjects] = useState('')
  const [jql, setJql] = useState('')
  const [open, setOpen] = useState<number | null>(null)
  const data = useQuery({
    queryKey: ['imports'],
    queryFn: () => api<{ configured: boolean; runs: ImportRun[] }>('/admin/imports'),
    refetchInterval: (q) => (q.state.data?.runs.some((r) => r.status === 'queued' || r.status === 'running') ? 3_000 : false),
  }).data
  if (!data) return null
  const keys = projects.split(/[,\s]+/).filter(Boolean).map((k) => k.toUpperCase())
  const start = (mode: string, list: string[], scope: string) => act(() => api('/admin/imports', { body: { mode, projects: list, jql: scope } }), ['imports'])
  const retry = async (run: ImportRun) => {
    let failed: ImportItem[] = []
    if (!(await act(async () => { failed = await api<ImportItem[]>(`/admin/imports/${run.id}`) }))) return
    const issues = [...new Set(failed.filter((i) => i.outcome === 'failed' && i.kind !== 'project').map((i) => i.key))]
    await start('import', run.projects, issues.length ? `key in (${issues.join(',')})` : run.jql)
  }
  return (
    <div className="card" data-testid="imports">
      <h3>{t('admin.import')}</h3>
      <p className="muted">{t('admin.importUnverified')}</p>
      {!data.configured && <p className="muted">{t('admin.importOff')}</p>}
      {data.configured && (
        <div className="row">
          <Input aria-label={t('admin.importProjects')} placeholder={t('admin.importProjects')} style={{ width: 240 }} value={projects} onChange={setProjects} />
          <Input aria-label={t('admin.importJql')} placeholder={t('admin.importJql')} style={{ width: 360 }} value={jql} onChange={setJql} />
          <Button disabled={!keys.length} onClick={() => start('preview', keys, jql)}>{t('admin.importPreview')}</Button>
          <Button theme="solid" disabled={!keys.length} onClick={() => start('import', keys, jql)}>{t('admin.importStart')}</Button>
          <Button disabled={!keys.length} onClick={() => start('merge', keys, jql)}>{t('admin.importMerge')}</Button>
          <Button disabled={!keys.length} onClick={() => start('workflow', keys, '')}>{t('admin.importWorkflow')}</Button>
        </div>
      )}
      {data.runs.map((r) => (
        <div key={r.id} style={{ marginTop: 12 }}>
          <div className="row">
            <strong>#{r.id} {t(modeLabels[r.mode])} · {r.projects.join(', ')}</strong>
            <span>{t(`import.status.${r.status}` as 'import.status.done')}</span>
            <span className="muted">{formatTime(r.createdAt)}</span>
            {r.mode !== 'preview' && <Button size="small" onClick={() => setOpen(open === r.id ? null : r.id)}>{t('admin.importDetails')}</Button>}
            {r.mode === 'import' && r.status === 'done' && Object.values(r.summary.counts ?? {}).some((c) => c.failed > 0) && <Button size="small" onClick={() => retry(r)}>{t('admin.importRetry')}</Button>}
          </div>
          {r.error && <div className="required">{['unauthorized', 'hq_not_configured', 'writeback_off', 'writeback_paused'].includes(r.error) ? t(`import.reason.${r.error}` as 'import.reason.unauthorized') : r.error}</div>}
          {r.summary.preview && <div>{t('admin.importEstimate', { issues: r.summary.preview.issues, attachments: r.summary.preview.attachments, size: Math.ceil(r.summary.preview.attachmentBytes / 1048576) })}</div>}
          {Object.entries(r.summary.counts ?? {}).map(([kind, c]) => <div key={kind} className="muted">{t('admin.importCounts', { kind: t(`import.kind.${kind}` as 'import.kind.issue'), ...c })}{c.conflict ? ` · ${t('admin.importConflicts', { count: c.conflict })}` : ''}</div>)}
          {open === r.id && <ImportItems run={r} />}
        </div>
      ))}
    </div>
  )
}

const modeLabels = { preview: 'admin.importPreview', import: 'admin.import', merge: 'admin.importMerge', workflow: 'admin.importWorkflow', push_preview: 'admin.pushPreview', push: 'admin.push' } as const

interface Conflict { key: string; summary: string; field: string; name: string; local: string; hq: string; detectedAt: string; overdue: boolean }

const conflictFields: Record<string, string> = {
  summary: 'summary', description: 'description', environment: 'environment', status: 'status', type_id: 'typeId', priority_id: 'priorityId',
  assignee_id: 'assigneeId', reporter_id: 'reporterId', labels: 'labels', duedate: 'duedate', original_estimate: 'originalEstimate',
  remaining_estimate: 'remainingEstimate', components: 'componentIds', fix: 'fixVersionIds', affects: 'affectedVersionIds',
  parent_id: 'parentId', epic_id: 'epicId', parent_link_id: 'parentLinkId',
}

function Conflicts() {
  const { t } = useT()
  const act = useAction()
  const data = useQuery({ queryKey: ['conflicts'], queryFn: () => api<Conflict[]>('/admin/conflicts'), refetchInterval: 10_000 }).data
  if (!data?.length) return null
  const resolve = (c: Conflict, choice: 'hq' | 'local') => act(() => api('/admin/conflicts', { body: { key: c.key, field: c.field, choice } }), ['conflicts'], ['issue'])
  return (
    <div className="card" data-testid="conflicts">
      <h3>{t('conflict.title')}（{data.length}）</h3>
      <p className="muted">{t('conflict.hint')}</p>
      <table className="grid">
        <thead><tr><th>{t('field.key')}</th><th>{t('conflict.field')}</th><th>{t('conflict.local')}</th><th>{t('conflict.hq')}</th><th /></tr></thead>
        <tbody>
          {data.map((c) => (
            <tr key={`${c.key} ${c.field}`}>
              <td><a href={`/browse/${c.key}`}>{c.key}</a> {c.overdue && <Tag color="red">{t('conflict.overdue')}</Tag>}</td>
              <td>{c.name || t(`field.${conflictFields[c.field]}` as 'field.summary')}</td>
              <td style={{ whiteSpace: 'pre-wrap', maxWidth: 320 }}>{c.local || t('common.none')}</td>
              <td style={{ whiteSpace: 'pre-wrap', maxWidth: 320 }}>{c.hq || t('common.none')}</td>
              <td className="row">
                <Button size="small" onClick={() => resolve(c, 'local')}>{t('conflict.keepLocal')}</Button>
                <Button size="small" onClick={() => resolve(c, 'hq')}>{t('conflict.useHQ')}</Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

interface WritebackStatus {
  env: string; enabled: boolean; verifiedOps: string[]; paused: boolean; restoreHold: boolean; reason: string
  projects: { key: string; name: string; writeback: boolean; notify: string | null }[]
  unconfirmed: { key: string; attemptedAt: string }[]
}

function Writeback() {
  const { t } = useT()
  const act = useAction()
  const [notify, setNotify] = useState<Record<string, string>>({})
  const data = useQuery({ queryKey: ['writeback'], queryFn: () => api<WritebackStatus>('/admin/writeback') }).data
  if (!data || !data.projects.length) return null
  const refresh = [['writeback'], ['imports']]
  const run = (mode: string, key: string) => act(() => api('/admin/imports', { body: { mode, projects: [key], jql: '' } }), ...refresh)
  return (
    <div className="card" data-testid="writeback">
      <h3>{t('admin.writeback')}</h3>
      <p className="muted">{t('admin.writebackUnverified')}</p>
      {data.env === 'dev' && <p>{t('error.writeback_dev')}</p>}
      {data.env !== 'dev' && !data.enabled && <p>{t('error.writeback_off')}</p>}
      {data.env === 'prod' && <p className="muted">{t('admin.writebackVerified', { ops: data.verifiedOps.join(', ') || t('common.none') })}</p>}
      <div className="row">
        <Switch aria-label={t('admin.writebackPause')} checked={data.paused} onChange={(paused) => act(() => api('/admin/writeback', { method: 'PUT', body: { paused } }), ...refresh)} />
        <span>{t('admin.writebackPause')}{data.paused && data.reason ? `：${data.reason}` : ''}</span>
      </div>
      {data.restoreHold && (
        <div className="row">
          <span className="required">{t('admin.restoreHold')}</span>
          <Button size="small" onClick={() => act(() => api('/admin/writeback', { method: 'PUT', body: { releaseHold: true } }), ...refresh)}>{t('admin.releaseHold')}</Button>
        </div>
      )}
      <table className="grid">
        <thead><tr><th>{t('nav.projects')}</th><th>{t('admin.writebackNotify')}</th><th>{t('admin.writebackEnable')}</th><th /></tr></thead>
        <tbody>
          {data.projects.map((p) => {
            const choice = p.notify ?? notify[p.key]
            return (
              <tr key={p.key}>
                <td>{p.key} {p.name}</td>
                <td>
                  <Select size="small" aria-label={`${t('admin.writebackNotify')} ${p.key}`} placeholder={t('admin.writebackNotify')} style={{ width: 260 }} disabled={p.writeback} value={choice}
                    optionList={[{ value: 'suppress', label: t('admin.notifySuppress') }, { value: 'accept', label: t('admin.notifyAccept') }]}
                    onChange={(v) => setNotify((n) => ({ ...n, [p.key]: v as string }))} />
                </td>
                <td><Switch size="small" aria-label={`${t('admin.writebackEnable')} ${p.key}`} checked={p.writeback} disabled={!p.writeback && !choice}
                  onChange={(enabled) => act(() => api(`/admin/writeback/projects/${p.key}`, { method: 'PUT', body: { enabled, notify: choice } }), ...refresh)} /></td>
                <td className="row">
                  <Button size="small" onClick={() => run('push_preview', p.key)}>{t('admin.pushPreview')}</Button>
                  <Button size="small" disabled={!data.enabled || data.paused || data.restoreHold || !p.writeback} onClick={() => run('push', p.key)}>{t('admin.push')}</Button>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
      {data.unconfirmed.map((u) => (
        <div key={u.key} className="row">
          <span className="required">{u.key}：{t('import.reason.create_unconfirmed')}</span>
          <Button size="small" onClick={() => act(() => api(`/admin/writeback/creates/${u.key}`, { method: 'DELETE' }), ...refresh)}>{t('admin.writebackReset')}</Button>
        </div>
      ))}
    </div>
  )
}

export default function Admin() {
  const { t } = useT()
  const act = useAction()
  const me = useMe().data
  const users = useQuery({ queryKey: ['admin-users'], queryFn: () => api<User[]>('/admin/users'), enabled: !!me?.isAdmin })
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<Group[]>('/groups') })
  const [groupName, setGroupName] = useState('')
  const [placeholder, setPlaceholder] = useState({ hqUsername: '', displayName: '' })
  if (!me?.isAdmin) return <div className="card">{t('error.forbidden')}</div>
  const nameOf = (id: number) => users.data?.find((u) => u.id === id)?.displayName ?? `#${id}`
  return (
    <>
      <div className="card">
        <h3>{t('admin.users')}</h3>
        <table className="grid">
          <thead><tr><th>{t('field.name')}</th><th>{t('login.username')}</th><th>{t('admin.kind')}</th><th>{t('admin.hqUsername')}</th><th>{t('admin.active')}</th><th>{t('admin.isAdmin')}</th></tr></thead>
          <tbody>
            {users.data?.map((u) => (
              <tr key={u.id}>
                <td>{u.displayName}</td>
                <td>{u.username}</td>
                <td>{t(`admin.kind.${u.kind}` as 'admin.kind.ldap')}</td>
                <td><HQName user={u} key={u.hqUsername} /></td>
                <td><Switch size="small" aria-label={`${t('admin.active')} ${u.username}`} checked={u.active} disabled={u.id === me.id} onChange={(active) => act(() => api(`/admin/users/${u.id}/active`, { body: { active } }), ['admin-users'])} /></td>
                <td><Switch size="small" aria-label={`${t('admin.isAdmin')} ${u.username}`} checked={u.isAdmin} disabled={u.id === me.id} onChange={(isAdmin) => act(() => api(`/admin/users/${u.id}/admin`, { body: { isAdmin } }), ['admin-users'])} /></td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="row" style={{ marginTop: 12 }}>
          <Input aria-label={t('admin.hqUsername')} placeholder={t('admin.hqUsername')} style={{ width: 200 }} value={placeholder.hqUsername} onChange={(v) => setPlaceholder({ ...placeholder, hqUsername: v })} />
          <Input aria-label={t('field.name')} placeholder={t('field.name')} style={{ width: 200 }} value={placeholder.displayName} onChange={(v) => setPlaceholder({ ...placeholder, displayName: v })} />
          <Button onClick={async () => { if (await act(() => api('/admin/users/placeholder', { body: placeholder }), ['admin-users'])) setPlaceholder({ hqUsername: '', displayName: '' }) }}>{t('admin.addPlaceholder')}</Button>
        </div>
      </div>
      <div className="card">
        <h3>{t('admin.groups')}</h3>
        <div className="row" style={{ marginBottom: 12 }}>
          <Input aria-label={t('admin.groupName')} placeholder={t('admin.groupName')} style={{ width: 240 }} value={groupName} onChange={setGroupName} />
          <Button onClick={async () => { if (await act(() => api('/admin/groups', { body: { name: groupName } }), ['groups'])) setGroupName('') }}>{t('admin.addGroup')}</Button>
        </div>
        {groups.data?.map((g) => (
          <div key={g.id} className="group" data-group={g.name}>
            <strong>{g.name}</strong>
            <div className="row">
              {g.member_ids.map((id) => (
                <span key={id} className="chip">{nameOf(id)}
                  <button aria-label={`${t('common.remove')} ${nameOf(id)}`} onClick={() => act(() => api(`/admin/groups/${g.id}/members/${id}`, { method: 'DELETE' }), ['groups'])}>×</button>
                </span>
              ))}
              <UserSelect testId={`group-add-${g.name}`} value={null} onChange={(id) => id && act(() => api(`/admin/groups/${g.id}/members/${id}`, { method: 'POST' }), ['groups'])} />
            </div>
          </div>
        ))}
      </div>
      <SearchIndex />
      <Backup />
      <Imports />
      <Conflicts />
      <Writeback />
    </>
  )
}
