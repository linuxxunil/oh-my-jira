import { Banner, Modal } from '@douyinfe/semi-ui-19'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { FieldInput, fieldLabel } from '../components/FieldInput'
import { useT } from '../i18n'
import { api, ApiError } from '../lib/api'
import { showError, useLookups, useProjectConfig } from '../lib/hooks'
import type { Issue, ScreenField } from '../lib/types'

/** 欄位目前值；空值為 null（與後端比較方式一致）。 */
export function fieldValue(issue: Issue, field: string): unknown {
  const v = field.startsWith('cf_') ? issue.custom[field.slice(3)] : (issue as unknown as Record<string, unknown>)[field]
  if (v === undefined || v === '' || (Array.isArray(v) && v.length === 0)) return null
  return v
}

export default function EditIssueModal({ issue, onClose }: { issue: Issue; onClose: () => void }) {
  const { t } = useT()
  const queries = useQueryClient()
  const config = useProjectConfig(issue.projectKey).data
  const lookups = useLookups().data
  const screen = useQuery({
    queryKey: ['screen', issue.projectKey, issue.typeId, 'edit'],
    queryFn: () => api<ScreenField[]>(`/projects/${issue.projectKey}/screens?kind=edit&typeId=${issue.typeId}`),
  }).data
  // 開啟編輯當下的版本，用來偵測他人是否改了同一欄位
  const [original, setOriginal] = useState(issue)
  const [changes, setChanges] = useState<Record<string, unknown>>({})
  const [conflict, setConflict] = useState<Record<string, unknown>>()
  const [busy, setBusy] = useState(false)

  const save = async () => {
    setBusy(true)
    try {
      const seen = Object.fromEntries(Object.keys(changes).map((f) => [f, conflict && f in conflict ? conflict[f] : fieldValue(original, f)]))
      await api(`/issues/${issue.key}`, { method: 'PATCH', body: { changes, original: seen } })
      await queries.invalidateQueries({ queryKey: ['issue'] })
      onClose()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'edit_conflict') {
        setConflict((e.body as { data: Record<string, unknown> }).data)
        const latest = await api<{ issue: Issue }>(`/issues/${issue.key}`)
        setOriginal(latest.issue)
      } else showError(e)
    } finally {
      setBusy(false)
    }
  }

  const describe = (field: string, v: unknown) => {
    if (field === 'priorityId') return lookups?.priorities.find((p) => p.id === v)?.name ?? ''
    return typeof v === 'string' ? v : JSON.stringify(v)
  }

  return (
    <Modal title={`${t('issue.edit')} ${issue.key}`} visible width={720} onCancel={onClose} onOk={save} maskClosable={false}
      okText={conflict ? t('issue.overwrite') : t('common.save')} cancelText={t('common.cancel')} confirmLoading={busy}
      okButtonProps={{ disabled: Object.keys(changes).length === 0 }}>
      <div className="stack" style={{ maxHeight: '65vh', overflowY: 'auto', paddingRight: 8 }}>
        {conflict && (
          <Banner type="warning" closeIcon={null} description={
            <div>
              {t('issue.conflict')}
              {Object.entries(conflict).map(([f, v]) => (
                <div key={f}><strong>{fieldLabel(f, lookups)}</strong>：{describe(f, v)}</div>
              ))}
            </div>
          } />
        )}
        {config && lookups && screen?.map((f) => (
          <div className="form-item" key={f.field}>
            <span>{fieldLabel(f.field, lookups)}{f.required && <em className="required"> *</em>}</span>
            <FieldInput field={f.field} value={f.field in changes ? changes[f.field] : fieldValue(issue, f.field)} config={config} lookups={lookups}
              issueKey={issue.key} userName={f.field === 'assigneeId' ? issue.assigneeName : issue.reporterName}
              onChange={(v) => setChanges((all) => ({ ...all, [f.field]: v }))} />
          </div>
        ))}
      </div>
    </Modal>
  )
}
