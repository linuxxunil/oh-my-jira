import { Select } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'

export interface Brief { id: number; username: string; displayName: string }

interface Props {
  value: number | null | undefined
  /** 目前選取者的名稱（不在搜尋結果中時用來顯示）。 */
  selectedName?: string | null
  onChange: (id: number | null, user?: Brief) => void
  testId?: string
  autoFocus?: boolean
}

export function UserSelect({ value, selectedName, onChange, testId, autoFocus }: Props) {
  const { t } = useT()
  const [q, setQ] = useState('')
  const [picked, setPicked] = useState<Brief>()
  const users = useQuery({ queryKey: ['users', q], queryFn: () => api<Brief[]>(`/users?q=${encodeURIComponent(q)}`) })
  const list = users.data ?? []
  const options = list.map((u) => ({ value: u.id, label: `${u.displayName} (${u.username})` }))
  if (value != null && !list.some((u) => u.id === value)) {
    options.unshift({ value, label: picked?.id === value ? picked.displayName : (selectedName ?? `#${value}`) })
  }
  return (
    <div data-testid={testId}>
      <Select
        filter
        remote
        showClear
        autoFocus={autoFocus}
        defaultOpen={autoFocus}
        style={{ width: '100%', minWidth: 200 }}
        placeholder={t('common.pickUser')}
        value={value ?? undefined}
        optionList={options}
        onSearch={setQ}
        onChange={(v) => {
          const id = (v as number | undefined) ?? null
          const user = list.find((u) => u.id === id)
          setPicked(user)
          onChange(id, user)
        }}
      />
    </div>
  )
}
