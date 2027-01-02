import { Button, ButtonGroup, TextArea } from '@douyinfe/semi-ui-19'
import { useRef, useState } from 'react'
import { useT } from '../i18n'
import { UserSelect } from './UserSelect'
import { Wiki } from './Wiki'

interface Props {
  value: string
  onChange: (v: string) => void
  issueKey?: string
  label: string
  rows?: number
}

const tools: { id: string; text: string; before: string; after?: string }[] = [
  { id: 'bold', text: 'B', before: '*', after: '*' },
  { id: 'italic', text: 'I', before: '_', after: '_' },
  { id: 'heading', text: 'H', before: 'h3. ' },
  { id: 'bullet', text: '•', before: '* ' },
  { id: 'numbered', text: '1.', before: '# ' },
  { id: 'code', text: '{ }', before: '{code}\n', after: '\n{code}' },
  { id: 'quote', text: '❝', before: '{quote}\n', after: '\n{quote}' },
  { id: 'link', text: '🔗', before: '[', after: '|https://]' },
  { id: 'table', text: '▦', before: '||A||B||\n|1|2|\n' },
]

export function WikiEditor({ value, onChange, issueKey, label, rows = 6 }: Props) {
  const { t } = useT()
  const area = useRef<HTMLTextAreaElement>(null)
  const [preview, setPreview] = useState(false)
  const [mention, setMention] = useState(false)

  const insert = (before: string, after = '') => {
    const el = area.current
    const start = el?.selectionStart ?? value.length
    const end = el?.selectionEnd ?? value.length
    onChange(value.slice(0, start) + before + value.slice(start, end) + after + value.slice(end))
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(start + before.length, end + before.length)
    })
  }

  return (
    <div className="wiki-editor">
      <div className="row" style={{ marginBottom: 6 }}>
        <ButtonGroup size="small">
          {[...tools.map((b) => (
            <Button key={b.id} type="tertiary" title={t(`editor.${b.id}` as 'editor.bold')} aria-label={t(`editor.${b.id}` as 'editor.bold')} disabled={preview} onClick={() => insert(b.before, b.after)}>
              {b.text}
            </Button>
          )),
          <Button key="mention" type="tertiary" title={t('editor.mention')} aria-label={t('editor.mention')} disabled={preview} onClick={() => setMention((m) => !m)}>@</Button>]}
        </ButtonGroup>
        <Button size="small" type={preview ? 'primary' : 'tertiary'} onClick={() => setPreview((p) => !p)}>
          {preview ? t('editor.write') : t('editor.preview')}
        </Button>
        {mention && !preview && (
          <UserSelect value={null} autoFocus onChange={(_, u) => { if (u) insert(`[~${u.username}] `); setMention(false) }} />
        )}
      </div>
      {preview ? (
        <div className="preview"><Wiki text={value} issueKey={issueKey} /></div>
      ) : (
        <TextArea ref={area} aria-label={label} value={value} rows={rows} autosize={{ minRows: rows, maxRows: 24 }} onChange={onChange} />
      )}
    </div>
  )
}
