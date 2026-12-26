import { Select } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'

export interface PickedIssue { id: number; key: string; summary: string }

interface Props {
  value: number | null | undefined
  onChange: (id: number | null, issue?: PickedIssue) => void
  label: string
  kind?: 'epic' | 'standard' | 'subtask'
}

/** 以編號或摘要選一張議題。 */
export function IssuePicker({ value, onChange, label, kind }: Props) {
  const { t } = useT()
  const [q, setQ] = useState('')
  const [picked, setPicked] = useState<PickedIssue>()
  const found = useQuery({ queryKey: ['issue-picker', kind ?? '', q], queryFn: () => api<PickedIssue[]>(`/issue-picker?q=${encodeURIComponent(q)}&kind=${kind ?? ''}`) })
  const list = found.data ?? []
  const options = list.map((i) => ({ value: i.id, label: `${i.key} ${i.summary}` }))
  if (value != null && !list.some((i) => i.id === value)) {
    options.unshift({ value, label: picked?.id === value ? `${picked.key} ${picked.summary}` : `#${value}` })
  }
  return (
    <Select aria-label={label} filter remote showClear style={{ width: '100%', minWidth: 240 }} placeholder={t('common.pickIssue')}
      value={value ?? undefined} optionList={options} onSearch={setQ}
      onChange={(v) => {
        const id = (v as number | undefined) ?? null
        const issue = list.find((i) => i.id === id)
        setPicked(issue)
        onChange(id, issue)
      }} />
  )
}
