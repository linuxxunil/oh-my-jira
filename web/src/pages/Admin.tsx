import { Button, Input, Switch } from '@douyinfe/semi-ui-19'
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
    </>
  )
}
