import { Button, Input, Modal } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { showError } from '../lib/hooks'

export interface Grant { userId: number | null; groupId: number | null; level: 'view' | 'edit' | 'admin' }
export interface StructureInfo { id: number; name: string; description: string; ownerId: number; everyoneLevel: string; level: string; grants: Grant[] }

export default function Structures() {
  const { t } = useT()
  const navigate = useNavigate()
  const list = useQuery({ queryKey: ['structures'], queryFn: () => api<StructureInfo[]>('/structures') })
  const [name, setName] = useState<string | null>(null)
  const create = async () => {
    try {
      const { id } = await api<{ id: number }>('/structures', { body: { name } })
      navigate({ to: '/structures/$id', params: { id: String(id) } })
    } catch (e) {
      showError(e)
    }
  }
  return (
    <>
      <div className="row" style={{ justifyContent: 'space-between' }}>
        <h2>{t('nav.structures')}</h2>
        <Button theme="solid" onClick={() => setName('')}>{t('structure.create')}</Button>
      </div>
      <div className="card">
        {list.data?.length === 0 && <p className="muted">{t('common.none')}</p>}
        <ul className="plain">
          {list.data?.map((s) => (
            <li key={s.id}><Link to="/structures/$id" params={{ id: String(s.id) }}>{s.name}</Link> <span className="muted">{s.description}</span></li>
          ))}
        </ul>
      </div>
      {name !== null && (
        <Modal title={t('structure.create')} visible onCancel={() => setName(null)} onOk={create} okText={t('common.add')} cancelText={t('common.cancel')} okButtonProps={{ disabled: !name.trim() }}>
          <Input autoFocus aria-label={t('structure.name')} placeholder={t('structure.name')} value={name} onChange={setName} onEnterPress={create} />
        </Modal>
      )}
    </>
  )
}
