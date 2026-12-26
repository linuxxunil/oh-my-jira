import { Button, Modal, Select, Tag } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { useAction, useProjects } from '../lib/hooks'

interface Version { id: number; name: string; description: string; released: boolean; archived: boolean; releaseDate: string | null; total: number; done: number }

export default function Versions() {
  const { t } = useT()
  const act = useAction()
  const { key } = useParams({ strict: false }) as { key: string }
  const project = useProjects().data?.find((p) => p.key === key)
  const admin = project?.permissions.includes('administer')
  const list = useQuery({ queryKey: ['versions', key], queryFn: () => api<Version[]>(`/projects/${key}/version-progress`), staleTime: 0 })
  const [releasing, setReleasing] = useState<Version>()
  const [moveTo, setMoveTo] = useState<string | number>('keep')
  const save = (v: Version, change: Partial<Version>) => act(() => api(`/projects/${key}/versions/${v.id}`, {
    method: 'PUT', body: { name: v.name, description: v.description, released: v.released, archived: v.archived, releaseDate: v.releaseDate, ...change },
  }), ['versions', key], ['config', key])
  const release = async (v: Version, to: string | number) => {
    if (await act(() => api(`/projects/${key}/versions/${v.id}/release`, { body: { moveTo: to } }), ['versions', key], ['config', key])) setReleasing(undefined)
  }
  return (
    <>
      <h2>{project?.name} · {t('settings.versions')}</h2>
      <div className="card">
        <table className="grid">
          <tbody>
            {list.data?.length === 0 && <tr><td className="muted">{t('common.none')}</td></tr>}
            {list.data?.map((v) => (
              <tr key={v.id}>
                <td>
                  <Link to="/search" search={{ jql: `project = ${key} AND fixVersion = "${v.name}" ORDER BY status` }}>{v.name}</Link>{' '}
                  {v.released && <Tag color="green">{t('version.released')}</Tag>}{v.archived && <Tag>{t('version.archived')}</Tag>}
                </td>
                <td>{v.releaseDate}</td>
                <td style={{ width: 260 }}><progress max={v.total || 1} value={v.done} /> {v.done} / {v.total}</td>
                <td style={{ textAlign: 'right' }}>
                  {admin && !v.released && <Button size="small" onClick={() => { if (v.done < v.total) { setMoveTo('keep'); setReleasing(v) } else release(v, 'keep') }}>{t('version.release')}</Button>}
                  {admin && v.released && <Button size="small" theme="borderless" onClick={() => save(v, { released: false })}>{t('version.unrelease')}</Button>}
                  {admin && <Button size="small" theme="borderless" onClick={() => save(v, { archived: !v.archived })}>{v.archived ? t('version.unarchive') : t('version.archive')}</Button>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {releasing && (
        <Modal title={`${t('version.release')}：${releasing.name}`} visible onCancel={() => setReleasing(undefined)} onOk={() => release(releasing, moveTo)}
          okText={t('version.release')} cancelText={t('common.cancel')}>
          <div className="stack">
            <p>{t('version.unfinished', { count: releasing.total - releasing.done })}</p>
            <Select aria-label={t('version.moveTo')} style={{ width: '100%' }} value={moveTo as string} onChange={(v) => setMoveTo(v as string | number)}
              optionList={[{ value: 'keep', label: t('version.keep') }, ...(list.data ?? []).filter((v) => !v.released && !v.archived && v.id !== releasing.id).map((v) => ({ value: v.id, label: v.name }))]} />
          </div>
        </Modal>
      )}
    </>
  )
}
