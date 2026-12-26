import { Button, Modal, Select } from '@douyinfe/semi-ui-19'
import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { showError, useLookups, useProjectConfig } from '../lib/hooks'
import type { Issue, Transition } from '../lib/types'
import { fieldValue } from '../pages/EditIssueModal'
import { FieldInput, fieldLabel } from './FieldInput'
import { WikiEditor } from './WikiEditor'

export function TransitionButtons({ issue, transitions }: { issue: Issue; transitions: Transition[] }) {
  const { t } = useT()
  const queries = useQueryClient()
  const config = useProjectConfig(issue.projectKey).data
  const lookups = useLookups().data
  const [open, setOpen] = useState<Transition>()
  const [fields, setFields] = useState<Record<string, unknown>>({})
  const [busy, setBusy] = useState(false)

  const run = async (transition: Transition, values: Record<string, unknown>) => {
    setBusy(true)
    try {
      await api(`/issues/${issue.key}/transitions`, { body: { transitionId: transition.id, fields: values } })
      setOpen(undefined)
      await queries.invalidateQueries({ queryKey: ['issue'] })
    } catch (e) {
      showError(e)
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      {transitions.map((tr) => (
        <Button key={tr.id} theme="light" loading={busy && !open} onClick={() => {
          if (!tr.screen?.length) return run(tr, {})
          setFields({})
          setOpen(tr)
        }}>{tr.name}</Button>
      ))}
      {open && config && lookups && (
        <Modal title={`${open.name} ${issue.key}`} visible width={640} maskClosable={false} onCancel={() => setOpen(undefined)}
          okText={open.name} cancelText={t('common.cancel')} confirmLoading={busy} onOk={() => run(open, fields)}>
          <div className="stack" style={{ maxHeight: '60vh', overflowY: 'auto', paddingRight: 8 }}>
            {open.screen?.map((f) => (
              <div className="form-item" key={f.field}>
                <span>{fieldLabel(f.field === 'resolutionId' ? 'resolution' : f.field, lookups)}{f.required && <em className="required"> *</em>}</span>
                {f.field === 'comment' ? (
                  <WikiEditor label={t('field.comment')} value={(fields.comment as string) ?? ''} issueKey={issue.key} rows={3} onChange={(comment) => setFields((all) => ({ ...all, comment }))} />
                ) : f.field === 'resolutionId' ? (
                  <Select aria-label={t('field.resolution')} style={{ width: '100%' }} showClear value={fields.resolutionId as number}
                    optionList={lookups.resolutions.map((r) => ({ value: r.id, label: r.name }))} onChange={(v) => setFields((all) => ({ ...all, resolutionId: v ?? null }))} />
                ) : (
                  <FieldInput field={f.field} config={config} lookups={lookups} issueKey={issue.key}
                    value={f.field in fields ? fields[f.field] : fieldValue(issue, f.field)} onChange={(v) => setFields((all) => ({ ...all, [f.field]: v }))} />
                )}
              </div>
            ))}
          </div>
        </Modal>
      )}
    </>
  )
}
