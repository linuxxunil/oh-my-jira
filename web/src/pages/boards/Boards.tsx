import { Button, Input, Modal, Select, Tag } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '../../i18n'
import { api } from '../../lib/api'
import { showError, useProjects } from '../../lib/hooks'
import type { Board } from './types'

export default function Boards() {
  const { t } = useT()
  const navigate = useNavigate()
  const projects = (useProjects().data ?? []).filter((p) => p.permissions.includes('manage_sprints'))
  const list = useQuery({ queryKey: ['boards'], queryFn: () => api<Board[]>('/boards') })
  const [form, setForm] = useState<{ name: string; type: string; projectKey?: string } | null>(null)
  const create = async () => {
    try {
      const { id } = await api<{ id: number }>('/boards', { body: { ...form, projectKey: form!.projectKey ?? projects[0]?.key } })
      navigate({ to: '/boards/$id', params: { id: String(id) } })
    } catch (e) {
      showError(e)
    }
  }
  return (
    <>
      <div className="row" style={{ justifyContent: 'space-between' }}>
        <h2>{t('nav.boards')}</h2>
        {projects.length > 0 && <Button theme="solid" onClick={() => setForm({ name: '', type: 'scrum' })}>{t('board.create')}</Button>}
      </div>
      <div className="card">
        {list.data?.length === 0 && <p className="muted">{t('common.none')}</p>}
        <ul className="plain">
          {list.data?.map((b) => (
            <li key={b.id}><Link to="/boards/$id" params={{ id: String(b.id) }}>{b.name}</Link> <Tag>{b.type === 'scrum' ? 'Scrum' : 'Kanban'}</Tag> <span className="muted">{b.projectKey}</span></li>
          ))}
        </ul>
      </div>
      {form && (
        <Modal title={t('board.create')} visible onCancel={() => setForm(null)} onOk={create} okText={t('common.add')} cancelText={t('common.cancel')} okButtonProps={{ disabled: !form.name.trim() }}>
          <div className="stack">
            <Input autoFocus aria-label={t('board.name')} placeholder={t('board.name')} value={form.name} onChange={(name) => setForm({ ...form, name })} />
            <Select aria-label={t('board.type')} style={{ width: '100%' }} value={form.type} optionList={[{ value: 'scrum', label: 'Scrum' }, { value: 'kanban', label: 'Kanban' }]} onChange={(v) => setForm({ ...form, type: v as string })} />
            <Select aria-label={t('field.project')} style={{ width: '100%' }} value={form.projectKey ?? projects[0]?.key} optionList={projects.map((p) => ({ value: p.key, label: p.name }))} onChange={(v) => setForm({ ...form, projectKey: v as string })} />
          </div>
        </Modal>
      )}
    </>
  )
}
