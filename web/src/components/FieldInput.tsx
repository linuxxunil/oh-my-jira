import { Input, InputNumber, Select, TagInput } from '@douyinfe/semi-ui-19'
import { translate } from '../i18n'
import { formatDuration, parseDuration } from '../lib/duration'
import type { CustomField, Lookups, ProjectConfig } from '../lib/types'
import { IssuePicker } from './IssuePicker'
import { UserSelect } from './UserSelect'
import { WikiEditor } from './WikiEditor'
import { useState } from 'react'

export const fieldLabel = (field: string, lookups?: Lookups) =>
  field.startsWith('cf_') ? (lookups?.customFields.find((f) => `cf_${f.id}` === field)?.name ?? field) : translate('field.' + field)

interface Props {
  field: string
  value: unknown
  onChange: (v: unknown) => void
  config: ProjectConfig
  lookups: Lookups
  issueKey?: string
  userName?: string | null
}

function DurationInput({ value, onChange, label }: { value: unknown; onChange: (v: unknown) => void; label: string }) {
  const [text, setText] = useState(formatDuration(value as number | null))
  const invalid = text.trim() !== '' && parseDuration(text) === null
  return (
    <Input aria-label={label} value={text} placeholder="1w 2d 3h 30m" validateStatus={invalid ? 'error' : 'default'}
      onChange={(v) => { setText(v); onChange(v.trim() === '' ? null : (parseDuration(v) ?? v)) }} />
  )
}

/** 依欄位代碼顯示對應的輸入元件；值的形式與 API 相同。 */
export function FieldInput({ field, value, onChange, config, lookups, issueKey, userName }: Props) {
  const label = fieldLabel(field, lookups)
  const select = (options: { value: number | string; label: string }[], multiple = false) => (
    <Select aria-label={label} style={{ width: '100%' }} multiple={multiple} showClear filter
      value={(value ?? (multiple ? [] : undefined)) as number} optionList={options}
      onChange={(v) => onChange(v ?? null)} />
  )
  const named = (list: { id: number; name: string }[], multiple = false) => select(list.map((x) => ({ value: x.id, label: x.name })), multiple)
  const text = () => <Input aria-label={label} value={(value as string) ?? ''} onChange={onChange} />
  const date = () => <Input aria-label={label} type="date" value={(value as string) ?? ''} onChange={(v) => onChange(v || null)} />
  const wiki = () => <WikiEditor label={label} value={(value as string) ?? ''} onChange={onChange} issueKey={issueKey} />
  const tags = () => <TagInput aria-label={label} separator={[' ', ',']} addOnBlur value={(value as string[]) ?? []} onChange={onChange} />
  const user = () => <UserSelect testId={`field-${field}`} value={value as number} selectedName={userName} onChange={onChange} />

  if (field.startsWith('cf_')) {
    const f = lookups.customFields.find((c) => `cf_${c.id}` === field) as CustomField | undefined
    if (!f) return null
    const options = f.options.map((o) => ({ value: o.value, label: o.value }))
    switch (f.type) {
      case 'textarea': return wiki()
      case 'number': return <InputNumber aria-label={label} value={(value as number) ?? ''} onNumberChange={onChange} />
      case 'date': return date()
      case 'select': return select(options)
      case 'multiselect': return select(options, true)
      case 'labels': return tags()
      case 'user': return user()
      case 'version': return named(config.versions)
      case 'cascade': {
        const v = (value ?? {}) as { parent?: string; child?: string }
        const children = f.options.find((o) => o.value === v.parent)?.children ?? []
        return (
          <div className="row">
            <Select aria-label={label} showClear style={{ width: 180 }} value={v.parent} optionList={options}
              onChange={(p) => onChange(p ? { parent: p } : null)} />
            <Select aria-label={label + ' 2'} showClear style={{ width: 180 }} value={v.child} disabled={!children.length}
              optionList={children.map((c) => ({ value: c, label: c }))} onChange={(c) => onChange({ parent: v.parent, child: c })} />
          </div>
        )
      }
      case 'unsupported': return <span className="muted">{JSON.stringify(value)}</span>
      default: return text()
    }
  }
  switch (field) {
    case 'epicId': return <IssuePicker label={label} kind="epic" value={value as number} onChange={onChange} />
    case 'parentLinkId':
    case 'parentId': return <IssuePicker label={label} value={value as number} onChange={onChange} />
    case 'summary': return text()
    case 'description':
    case 'environment': return wiki()
    case 'priorityId': return named(lookups.priorities)
    case 'assigneeId':
    case 'reporterId': return user()
    case 'labels': return tags()
    case 'componentIds': return named(config.components, true)
    case 'fixVersionIds':
    case 'affectedVersionIds': return named(config.versions.filter((v) => !v.archived), true)
    case 'duedate': return date()
    case 'originalEstimate':
    case 'remainingEstimate': return <DurationInput label={label} value={value} onChange={onChange} />
    default:
      return <InputNumber aria-label={label} hideButtons value={(value as number) ?? ''} onNumberChange={(n) => onChange(Number.isFinite(n) ? n : null)} />
  }
}
