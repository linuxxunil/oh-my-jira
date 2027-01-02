import { Button, Select } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { UserSelect } from '../components/UserSelect'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { useAction, useProjects } from '../lib/hooks'
import type { Named } from '../lib/types'

interface Actor { id: number; role_id: number; user_name: string | null; group_name: string | null }
export interface Group { id: number; name: string; member_ids: number[] }

export default function Members() {
  const { t } = useT()
  const { key } = useParams({ strict: false }) as { key: string }
  const act = useAction()
  const canAdmin = useProjects().data?.find((p) => p.key === key)?.permissions.includes('administer')
  const actors = useQuery({ queryKey: ['actors', key], queryFn: () => api<Actor[]>(`/projects/${key}/actors`) })
  const roles = useQuery({ queryKey: ['roles'], queryFn: () => api<Named[]>('/roles') })
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<Group[]>('/groups') })
  const [roleId, setRole] = useState(2)
  const [userId, setUser] = useState<number | null>(null)
  const [groupId, setGroup] = useState<number | null>(null)
  const roleName = (id: number) => roles.data?.find((r) => r.id === id)?.name
  const add = async () => {
    const body = userId ? { roleId, userId } : { roleId, groupId }
    if (await act(() => api(`/projects/${key}/actors`, { body }), ['actors', key], ['projects'])) {
      setUser(null)
      setGroup(null)
    }
  }
  return (
    <div className="card">
      <h3>{t('project.members')}</h3>
      {canAdmin && (
        <div className="row" style={{ marginBottom: 12 }}>
          <Select aria-label={t('member.role')} style={{ width: 140 }} value={roleId} onChange={(v) => setRole(v as number)}
            optionList={roles.data?.map((r) => ({ value: r.id, label: r.name }))} />
          <UserSelect testId="member-user" value={userId} onChange={(id) => { setUser(id); setGroup(null) }} />
          <Select aria-label={t('member.group')} placeholder={t('member.group')} showClear style={{ width: 180 }} value={groupId ?? undefined}
            optionList={groups.data?.map((g) => ({ value: g.id, label: g.name }))} onChange={(v) => { setGroup((v as number) ?? null); setUser(null) }} />
          <Button theme="solid" disabled={!userId && !groupId} onClick={add}>{t('common.add')}</Button>
        </div>
      )}
      <table className="grid">
        <thead><tr><th>{t('member.who')}</th><th>{t('member.role')}</th><th /></tr></thead>
        <tbody>
          {actors.data?.map((a) => (
            <tr key={a.id}>
              <td>{a.user_name ?? `${t('member.group')}：${a.group_name}`}</td>
              <td>{roleName(a.role_id)}</td>
              <td>{canAdmin && <Button size="small" type="danger" theme="borderless" onClick={() => act(() => api(`/projects/${key}/actors/${a.id}`, { method: 'DELETE' }), ['actors', key], ['projects'])}>{t('common.remove')}</Button>}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
