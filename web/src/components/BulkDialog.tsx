import { Button, Modal, Select, TagInput, Toast } from '@douyinfe/semi-ui-19'
import { useState } from 'react'
import { useT } from '../i18n'
import { api, ApiError } from '../lib/api'
import { errorText, showError, useLookups } from '../lib/hooks'
import { UserSelect } from './UserSelect'

interface Result { succeeded: string[]; failed: { key: string; code: string; params?: Record<string, string> }[] }

/** 批次編輯或轉換所選議題；結果逐筆列出失敗原因。 */
export function BulkDialog({ keys, onClose }: { keys: string[]; onClose: () => void }) {
  const { t } = useT()
  const lookups = useLookups().data
  const [assignee, setAssignee] = useState<number | null>(null)
  const [priority, setPriority] = useState<number>()
  const [labels, setLabels] = useState<string[]>([])
  const [status, setStatus] = useState<number>()
  const [resolution, setResolution] = useState<number>()
  const [busy, setBusy] = useState(false)
  const [result, setResult] = useState<Result>()

  const changes: Record<string, unknown> = { ...(assignee ? { assigneeId: assignee } : {}), ...(priority ? { priorityId: priority } : {}) }
  const editing = Object.keys(changes).length > 0 || labels.length > 0
  const run = async () => {
    setBusy(true)
    try {
      // 先改欄位再轉換；兩步的失敗都列出
      const all: Result = { succeeded: keys, failed: [] }
      const step = async (body: object) => {
        const r = await api<Result>('/bulk', { body: { keys: all.succeeded, ...body } })
        all.succeeded = r.succeeded
        all.failed.push(...r.failed)
      }
      if (editing) await step({ changes, addLabels: labels })
      if (status && all.succeeded.length) await step({ toStatus: status, fields: resolution ? { resolutionId: resolution } : {} })
      setResult(all)
      if (!all.failed.length) Toast.success(t('bulk.done', { count: all.succeeded.length }))
    } catch (e) {
      showError(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Modal title={t('bulk.title', { count: keys.length })} visible width={560} maskClosable={false} onCancel={onClose}
      footer={result ? <Button onClick={onClose}>{t('common.close')}</Button> : (
        <>
          <Button onClick={onClose}>{t('common.cancel')}</Button>
          <Button theme="solid" loading={busy} disabled={!editing && !status} onClick={run}>{t('bulk.apply')}</Button>
        </>
      )}>
      {result ? (
        <div className="stack">
          <p>{t('bulk.result', { ok: result.succeeded.length, failed: result.failed.length })}</p>
          <ul className="plain">{result.failed.map((f) => <li key={f.key + f.code}>{f.key}：{errorText(new ApiError(400, f.code, f.params))}</li>)}</ul>
        </div>
      ) : (
        <div className="stack">
          <div className="form-item"><span>{t('field.assigneeId')}</span><UserSelect testId="bulk-assignee" value={assignee} onChange={setAssignee} /></div>
          <label className="form-item"><span>{t('field.priorityId')}</span>
            <Select aria-label={t('field.priorityId')} showClear style={{ width: '100%' }} value={priority} onChange={(v) => setPriority(v as number)} optionList={lookups?.priorities.map((p) => ({ value: p.id, label: p.name })) ?? []} />
          </label>
          <label className="form-item"><span>{t('bulk.addLabels')}</span><TagInput aria-label={t('bulk.addLabels')} addOnBlur separator={[' ', ',']} value={labels} onChange={setLabels} /></label>
          <div className="form-item" data-testid="bulk-status"><span>{t('bulk.toStatus')}</span>
            <Select aria-label={t('bulk.toStatus')} showClear style={{ width: '100%' }} value={status} onChange={(v) => setStatus(v as number)} optionList={lookups?.statuses.map((s) => ({ value: s.id, label: s.name })) ?? []} />
          </div>
          {status && lookups?.statuses.find((s) => s.id === status)?.category === 'done' && (
            <label className="form-item"><span>{t('field.resolution')}</span>
              <Select aria-label={t('field.resolution')} showClear style={{ width: '100%' }} value={resolution} onChange={(v) => setResolution(v as number)} optionList={lookups.resolutions.map((r) => ({ value: r.id, label: r.name }))} />
            </label>
          )}
        </div>
      )}
    </Modal>
  )
}
