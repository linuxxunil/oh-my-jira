import { Modal, Select, Toast } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { showError, useLookups, useProjectConfig, useProjects } from '../lib/hooks'
import type { Issue, ScreenField } from '../lib/types'
import { FieldInput, fieldLabel } from './FieldInput'

interface Props {
  onClose: () => void
  projectKey?: string
  /** 建立子任務時的父 issue。 */
  parent?: { id: number; key: string }
  /** 有提供時留在原畫面，不跳到新議題。 */
  onCreated?: (issue: Issue) => void
}

export function CreateIssueModal({ onClose, projectKey, parent, onCreated }: Props) {
  const { t } = useT()
  const navigate = useNavigate()
  const projects = (useProjects().data ?? []).filter((p) => p.permissions.includes('create'))
  const [chosenProject, setProject] = useState(projectKey)
  const project = chosenProject ?? projects[0]?.key
  const config = useProjectConfig(project)
  const lookups = useLookups()
  const types = (config.data?.types ?? []).filter((x) => (parent ? x.kind === 'subtask' : x.kind !== 'subtask'))
  const [chosenType, setType] = useState<number>()
  const typeId = types.some((x) => x.id === chosenType) ? chosenType : (types.find((x) => x.name === 'Task') ?? types[0])?.id
  const screen = useQuery({
    queryKey: ['screen', project, typeId, 'create'],
    queryFn: () => api<ScreenField[]>(`/projects/${project}/screens?kind=create&typeId=${typeId}`),
    enabled: !!project && !!typeId,
  })
  const [fields, setFields] = useState<Record<string, unknown>>({})
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    setBusy(true)
    try {
      const body = { ...fields, ...(parent ? { parentId: parent.id } : {}) }
      const issue = await api<Issue>('/issues', { body: { projectKey: project, typeId, fields: body } })
      Toast.success(t('issue.created', { key: issue.key }))
      onClose()
      if (onCreated) onCreated(issue)
      else navigate({ to: '/browse/$key', params: { key: issue.key } })
    } catch (e) {
      showError(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={parent ? t('issue.createSubtask', { key: parent.key }) : t('nav.create')} visible width={720}
      onCancel={onClose} onOk={submit} okText={t('nav.create')} cancelText={t('common.cancel')} confirmLoading={busy}
      okButtonProps={{ disabled: !typeId }} maskClosable={false}>
      <div className="stack" style={{ maxHeight: '65vh', overflowY: 'auto', paddingRight: 8 }}>
        {!parent && (
          <label className="form-item"><span>{t('field.project')}</span>
            <Select aria-label={t('field.project')} style={{ width: '100%' }} value={project}
              optionList={projects.map((p) => ({ value: p.key, label: `${p.name} (${p.key})` }))}
              onChange={(v) => { setProject(v as string); setFields({}) }} />
          </label>
        )}
        <label className="form-item"><span>{t('field.type')}</span>
          <Select aria-label={t('field.type')} style={{ width: '100%' }} value={typeId}
            optionList={types.map((x) => ({ value: x.id, label: x.name }))} onChange={(v) => setType(v as number)} />
        </label>
        {config.data && lookups.data && screen.data?.filter((f) => f.field !== 'parentId').map((f) => (
          <div className="form-item" key={`${project}-${f.field}`}>
            <span>{fieldLabel(f.field, lookups.data)}{f.required && <em className="required"> *</em>}</span>
            <FieldInput field={f.field} value={fields[f.field]} config={config.data} lookups={lookups.data}
              onChange={(v) => setFields((all) => ({ ...all, [f.field]: v }))} />
          </div>
        ))}
      </div>
    </Modal>
  )
}
