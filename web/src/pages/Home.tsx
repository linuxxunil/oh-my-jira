import { Button, Input, Modal } from '@douyinfe/semi-ui-19'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { useAction, useMe, useProjects } from '../lib/hooks'

export default function Home() {
  const { t } = useT()
  const projects = useProjects()
  const me = useMe().data
  const act = useAction()
  const [form, setForm] = useState<{ key: string; name: string }>()
  return (
    <div className="card">
      <div className="card-head">
        <h3>{t('nav.projects')}</h3>
        {me?.isAdmin && <Button onClick={() => setForm({ key: '', name: '' })}>{t('project.new')}</Button>}
      </div>
      <table className="grid">
        <thead><tr><th>{t('field.name')}</th><th>{t('project.key')}</th></tr></thead>
        <tbody>
          {projects.data?.map((p) => (
            <tr key={p.key}><td><Link to="/projects/$key" params={{ key: p.key }}>{p.name}</Link></td><td>{p.key}</td></tr>
          ))}
        </tbody>
      </table>
      {projects.data?.length === 0 && <p className="muted">{t('project.empty')}</p>}
      {form && (
        <Modal title={t('project.new')} visible onCancel={() => setForm(undefined)} okText={t('nav.create')} cancelText={t('common.cancel')}
          onOk={async () => { if (await act(() => api('/projects', { body: form }), ['projects'])) setForm(undefined) }}>
          <div className="stack">
            <Input aria-label={t('project.key')} placeholder={t('project.keyHint')} value={form.key} onChange={(key) => setForm({ ...form, key: key.toUpperCase() })} />
            <Input aria-label={t('field.name')} placeholder={t('field.name')} value={form.name} onChange={(name) => setForm({ ...form, name })} />
          </div>
        </Modal>
      )}
    </div>
  )
}
