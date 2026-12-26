import { Button, Dropdown, Input, Modal, Select, TabPane, Tabs, Tag } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from '@tanstack/react-router'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { CreateIssueModal } from '../components/CreateIssueModal'
import { TransitionButtons } from '../components/TransitionButtons'
import { UserSelect } from '../components/UserSelect'
import { Wiki } from '../components/Wiki'
import { WikiEditor } from '../components/WikiEditor'
import { fieldLabel } from '../components/FieldInput'
import { useT } from '../i18n'
import { api, ApiError } from '../lib/api'
import { formatDuration } from '../lib/duration'
import { formatTime, showError, useAction, useLookups, useMe, useProjectConfig, useShortcut } from '../lib/hooks'
import type { Change, Issue, IssueView, Lookups, ProjectConfig, Related } from '../lib/types'
import EditIssueModal, { fieldValue } from './EditIssueModal'

const statusColor = { todo: 'grey', doing: 'blue', done: 'green' } as const

export function StatusTag({ issue }: { issue: Pick<Issue, 'statusName' | 'statusCategory'> }) {
  return <Tag color={statusColor[issue.statusCategory]} size="large">{issue.statusName}</Tag>
}

function Card({ title, extra, children }: { title: string; extra?: ReactNode; children: ReactNode }) {
  return (
    <section className="card" aria-label={title}>
      <div className="card-head"><h3>{title}</h3>{extra}</div>
      {children}
    </section>
  )
}

function Facts({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="facts">
      {rows.map(([k, v]) => (
        <div key={k}><dt>{k}</dt><dd>{v === null || v === undefined || v === '' ? <span className="muted">—</span> : v}</dd></div>
      ))}
    </dl>
  )
}

function customText(v: unknown, type: string, config?: ProjectConfig): string {
  if (v === null) return ''
  if (type === 'cascade') {
    const c = v as { parent: string; child?: string }
    return [c.parent, c.child].filter(Boolean).join(' - ')
  }
  if (type === 'version') return config?.versions.find((x) => x.id === v)?.name ?? `#${v}`
  if (Array.isArray(v)) return v.join(', ')
  return typeof v === 'object' ? JSON.stringify(v) : String(v)
}

function RelatedList({ items }: { items: Related[] }) {
  const { t } = useT()
  return (
    <table className="grid">
      <tbody>
        {items.map((r) => (
          <tr key={r.relation + r.key}>
            <td className="muted">{t(`relation.${r.relation}` as 'relation.epic')}</td>
            <td><Link to="/browse/$key" params={{ key: r.key }}>{r.key}</Link> {r.summary}</td>
            <td>{r.statusName}{r.refOnly && <Tag>{t('issue.refOnly')}</Tag>}{r.restricted && <Tag color="red">{t('issue.restricted')}</Tag>}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Activity({ view, lookups, commentFocus }: { view: IssueView; lookups?: Lookups; commentFocus: number }) {
  const { t } = useT()
  const act = useAction()
  const me = useMe().data
  const { issue, extras, permissions } = view
  const [tab, setTab] = useState('comments')
  const [draft, setDraft] = useState('')
  const [editing, setEditing] = useState<{ id: number; body: string }>()
  const [work, setWork] = useState({ timeSpent: '', comment: '' })
  const box = useRef<HTMLDivElement>(null)
  const history = useQuery({ queryKey: ['issue', issue.key, 'history', issue.version], queryFn: () => api<Change[]>(`/issues/${issue.key}/history`), enabled: tab === 'history' })
  const canWrite = permissions.includes('create') || permissions.includes('edit')
  const reload = ['issue']

  useEffect(() => {
    if (!commentFocus) return
    setTab('comments')
    requestAnimationFrame(() => box.current?.querySelector('textarea')?.focus())
  }, [commentFocus])

  return (
    <section className="card" aria-label={t('issue.activity')}>
      <Tabs type="line" activeKey={tab} onChange={setTab}>
        <TabPane tab={`${t('issue.comments')} (${extras.comments.length})`} itemKey="comments">
          {extras.comments.map((c) => (
            <article key={c.id} className="comment">
              <header><strong>{c.authorName}</strong> <span className="muted">{formatTime(c.createdAt)}{c.updatedAt !== c.createdAt && ` · ${t('issue.edited')}`}</span>
                <span className="spacer" />
                {(c.authorId === me?.id || permissions.includes('administer')) && <Button size="small" theme="borderless" onClick={() => setEditing({ id: c.id, body: c.body })}>{t('issue.edit')}</Button>}
                {(c.authorId === me?.id || permissions.includes('delete_content')) && (
                  <Button size="small" theme="borderless" type="danger" onClick={() => Modal.confirm({ title: t('issue.deleteComment'), okText: t('common.remove'), cancelText: t('common.cancel'),
                    onOk: async () => { await act(() => api(`/issues/${issue.key}/comments/${c.id}`, { method: 'DELETE' }), reload) } })}>{t('common.remove')}</Button>
                )}
              </header>
              {editing?.id === c.id ? (
                <div className="stack">
                  <WikiEditor label={t('issue.editComment')} value={editing.body} onChange={(body) => setEditing({ id: c.id, body })} issueKey={issue.key} />
                  <div className="row">
                    <Button theme="solid" onClick={async () => { if (await act(() => api(`/issues/${issue.key}/comments/${c.id}`, { method: 'PUT', body: { body: editing.body } }), reload)) setEditing(undefined) }}>{t('common.save')}</Button>
                    <Button onClick={() => setEditing(undefined)}>{t('common.cancel')}</Button>
                  </div>
                </div>
              ) : <Wiki text={c.body} issueKey={issue.key} />}
            </article>
          ))}
          {canWrite && !issue.refOnly && (
            <div className="stack" ref={box}>
              <WikiEditor label={t('issue.addComment')} value={draft} onChange={setDraft} issueKey={issue.key} rows={3} />
              <div><Button theme="solid" disabled={!draft.trim()} onClick={async () => { if (await act(() => api(`/issues/${issue.key}/comments`, { body: { body: draft } }), reload)) setDraft('') }}>{t('issue.addComment')}</Button></div>
            </div>
          )}
        </TabPane>
        <TabPane tab={t('issue.worklog')} itemKey="worklog">
          <table className="grid">
            <tbody>
              {extras.worklogs.map((w) => (
                <tr key={w.id}>
                  <td>{w.authorName}</td><td>{formatDuration(w.seconds)}</td><td>{formatTime(w.startedAt)}</td><td>{w.comment}</td>
                  <td>{(w.authorId === me?.id || permissions.includes('delete_content')) && <Button size="small" theme="borderless" type="danger" onClick={() => act(() => api(`/issues/${issue.key}/worklogs/${w.id}`, { method: 'DELETE' }), reload)}>{t('common.remove')}</Button>}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {permissions.includes('edit') && (
            <div className="row" style={{ marginTop: 12 }}>
              <Input aria-label={t('issue.timeSpent')} placeholder="1h 30m" style={{ width: 140 }} value={work.timeSpent} onChange={(timeSpent) => setWork({ ...work, timeSpent })} />
              <Input aria-label={t('issue.workComment')} placeholder={t('issue.workComment')} style={{ width: 320 }} value={work.comment} onChange={(comment) => setWork({ ...work, comment })} />
              <Button onClick={async () => { if (await act(() => api(`/issues/${issue.key}/worklogs`, { body: work }), reload)) setWork({ timeSpent: '', comment: '' }) }}>{t('issue.logWork')}</Button>
            </div>
          )}
        </TabPane>
        <TabPane tab={t('issue.history')} itemKey="history">
          <table className="grid">
            <tbody>
              {history.data?.slice().reverse().map((h) => h.items.map((item, n) => (
                <tr key={`${h.id}-${n}`}>
                  <td>{h.actorName}{h.source !== 'user' && <Tag>{t(`source.${h.source}` as 'source.sync')}</Tag>}</td>
                  <td className="muted">{formatTime(h.at)}</td>
                  <td>{historyField(item.field, lookups)}</td>
                  <td className="history-value">{item.fromText}</td><td>→</td><td className="history-value">{item.toText}</td>
                </tr>
              )))}
            </tbody>
          </table>
        </TabPane>
      </Tabs>
    </section>
  )
}

function historyField(field: string, lookups?: Lookups) {
  const label = fieldLabel(field, lookups)
  return label === 'field.' + field ? field : label
}

function LinkForm({ issue, lookups }: { issue: Issue; lookups: Lookups }) {
  const { t } = useT()
  const act = useAction()
  const options = lookups.linkTypes.flatMap((l) => [
    { value: `${l.id}:1`, label: l.outward },
    ...(l.inward !== l.outward ? [{ value: `${l.id}:0`, label: l.inward }] : []),
  ])
  const [type, setType] = useState(options[0]?.value)
  const [target, setTarget] = useState('')
  const [remote, setRemote] = useState({ url: '', title: '' })
  return (
    <div className="stack" style={{ marginTop: 12 }}>
      <div className="row">
        <Select aria-label={t('issue.linkType')} style={{ width: 180 }} value={type} optionList={options} onChange={(v) => setType(v as string)} />
        <Input aria-label={t('issue.linkTarget')} placeholder={t('issue.linkTarget')} style={{ width: 160 }} value={target} onChange={setTarget} />
        <Button disabled={!target.trim()} onClick={async () => {
          const [typeId, outward] = type!.split(':')
          if (await act(() => api(`/issues/${issue.key}/links`, { body: { typeId: Number(typeId), targetKey: target, outward: outward === '1' } }), ['issue'])) setTarget('')
        }}>{t('issue.addLink')}</Button>
      </div>
      <div className="row">
        <Input aria-label={t('issue.url')} placeholder="https://" style={{ width: 260 }} value={remote.url} onChange={(url) => setRemote({ ...remote, url })} />
        <Input aria-label={t('issue.linkTitle')} placeholder={t('issue.linkTitle')} style={{ width: 160 }} value={remote.title} onChange={(title) => setRemote({ ...remote, title })} />
        <Button disabled={!remote.url.trim()} onClick={async () => { if (await act(() => api(`/issues/${issue.key}/remote-links`, { body: remote }), ['issue'])) setRemote({ url: '', title: '' }) }}>{t('issue.addRemoteLink')}</Button>
      </div>
    </div>
  )
}

export default function IssuePage() {
  const { t } = useT()
  const { key } = useParams({ strict: false }) as { key: string }
  const query = useQuery({ queryKey: ['issue', key], queryFn: () => api<IssueView>(`/issues/${key}`) })
  const view = query.data
  const lookups = useLookups().data
  const config = useProjectConfig(view?.issue.projectKey).data
  const me = useMe().data
  const act = useAction()
  const [editing, setEditing] = useState(false)
  const [assigning, setAssigning] = useState(false)
  const [subtask, setSubtask] = useState(false)
  const [commentFocus, setCommentFocus] = useState(0)
  const file = useRef<HTMLInputElement>(null)

  const can = (p: string) => !!view?.permissions.includes(p) && !view.issue.refOnly
  const assign = async (assigneeId: number | null) => {
    if (!view) return
    await act(() => api(`/issues/${view.issue.key}`, { method: 'PATCH', body: { changes: { assigneeId } } }), ['issue'])
  }
  useShortcut('e', () => can('edit') && setEditing(true))
  useShortcut('a', () => can('assign') && setAssigning(true))
  useShortcut('i', () => can('assign') && me && assign(me.id))
  useShortcut('m', () => setCommentFocus((n) => n + 1))

  if (query.error) return <div className="card">{query.error instanceof ApiError && query.error.status === 404 ? t('error.not_found') : t('error.generic', { code: 'server' })}</div>
  if (!view || !lookups) return <div className="muted">{t('common.loading')}</div>
  const { issue, extras } = view

  const upload = async (files: FileList | null) => {
    for (const f of Array.from(files ?? [])) {
      const form = new FormData()
      form.append('file', f)
      if (!(await act(() => api(`/issues/${issue.key}/attachments`, { form }), ['issue']))) break
    }
  }
  const toggle = (what: 'watch' | 'vote', on: boolean) => act(() => api(`/issues/${issue.key}/${what}`, { method: on ? 'PUT' : 'DELETE' }), ['issue'])
  const names = (ids: number[], list?: { id: number; name: string }[]) => ids.map((id) => list?.find((x) => x.id === id)?.name ?? `#${id}`).join(', ')
  const canWrite = can('create') || can('edit')
  const isLocal = !issue.hqKey

  return (
    <div className="issue">
      <header className="issue-head">
        <div className="muted">
          <Link to="/projects/$key" params={{ key: issue.projectKey }}>{issue.projectKey}</Link> / {issue.key}
          {/-L\d+$/.test(issue.key) && <span className="tag-temp">{t('issue.temporaryKey')}</span>}
          {issue.voided && <Tag color="red">{t('issue.voided')}</Tag>}
          {issue.refOnly && <Tag>{t('issue.refOnly')}</Tag>}
          {issue.restricted && <Tag color="red">{t('issue.restricted')}</Tag>}
        </div>
        <h2>{issue.summary}</h2>
        <div className="row">
          <StatusTag issue={issue} />
          <TransitionButtons issue={issue} transitions={view.transitions} />
          {can('edit') && <Button onClick={() => setEditing(true)}>{t('issue.edit')}</Button>}
          {can('assign') && <Button onClick={() => setAssigning(true)}>{t('issue.assign')}</Button>}
          {can('assign') && issue.assigneeId !== me?.id && <Button onClick={() => assign(me!.id)}>{t('issue.assignToMe')}</Button>}
          {canWrite && <Button onClick={() => setCommentFocus((n) => n + 1)}>{t('issue.comment')}</Button>}
          {canWrite && <Button onClick={() => file.current?.click()}>{t('issue.attach')}</Button>}
          <input ref={file} type="file" multiple hidden data-testid="file-input" onChange={(e) => { upload(e.target.files); e.target.value = '' }} />
          {can('create') && issue.typeKind !== 'subtask' && <Button onClick={() => setSubtask(true)}>{t('issue.addSubtask')}</Button>}
          {isLocal && !issue.refOnly && (
            <Dropdown trigger="click" render={
              <Dropdown.Menu>
                <Dropdown.Item onClick={() => act(() => api(`/issues/${issue.key}/void`, { body: { voided: !issue.voided } }), ['issue'])}>
                  {issue.voided ? t('issue.unvoid') : t('issue.void')}
                </Dropdown.Item>
              </Dropdown.Menu>
            }>
              <Button aria-label={t('issue.more')}>…</Button>
            </Dropdown>
          )}
        </div>
      </header>

      <div className="issue-body">
        <div className="issue-main">
          <Card title={t('issue.details')}>
            <Facts rows={[
              [t('field.type'), issue.typeName],
              [t('field.priorityId'), issue.priorityName],
              [t('field.resolution'), issue.resolutionName ?? t('issue.unresolved')],
              [t('field.labels'), issue.labels.length ? issue.labels.map((l) => <Tag key={l}>{l}</Tag>) : ''],
              [t('field.componentIds'), names(issue.componentIds, config?.components)],
              [t('field.affectedVersionIds'), names(issue.affectedVersionIds, config?.versions)],
              [t('field.fixVersionIds'), names(issue.fixVersionIds, config?.versions)],
              ...lookups.customFields.filter((f) => issue.custom[f.id] !== undefined).map((f): [string, ReactNode] => [f.name, customText(fieldValue(issue, `cf_${f.id}`), f.type, config)]),
            ]} />
          </Card>
          <Card title={t('field.description')}>
            {issue.description ? <Wiki text={issue.description} issueKey={issue.key} version={issue.version} /> : <span className="muted">{t('common.none')}</span>}
          </Card>
          {issue.environment && <Card title={t('field.environment')}><Wiki text={issue.environment} issueKey={issue.key} version={issue.version} /></Card>}
          {extras.attachments.length > 0 && (
            <Card title={t('issue.attachments')}>
              <ul className="attachments">
                {extras.attachments.map((a) => (
                  <li key={a.id}>
                    {/^image\/(png|jpeg|gif|webp)$/.test(a.mime) && <img src={`/api/attachments/${a.id}`} alt="" />}
                    <a href={`/api/attachments/${a.id}`} target="_blank" rel="noreferrer">{a.filename}</a>
                    <span className="muted">{Math.ceil(a.size / 1024)} KB · {a.authorName}</span>
                    {canWrite && <Button size="small" theme="borderless" type="danger" onClick={() => act(() => api(`/issues/${issue.key}/attachments/${a.id}`, { method: 'DELETE' }), ['issue'])}>{t('common.remove')}</Button>}
                  </li>
                ))}
              </ul>
            </Card>
          )}
          {view.children.length > 0 && <Card title={t('issue.children')}><RelatedList items={view.children} /></Card>}
          <Card title={t('issue.links')}>
            {view.parents.length > 0 && <RelatedList items={view.parents} />}
            <table className="grid">
              <tbody>
                {extras.links.map((l) => (
                  <tr key={l.id}>
                    <td className="muted">{l.label}</td>
                    <td><Link to="/browse/$key" params={{ key: l.key }}>{l.key}</Link> {l.summary}</td>
                    <td>{l.statusName}</td>
                    <td>{can('edit') && <Button size="small" theme="borderless" type="danger" onClick={() => act(() => api(`/issues/${issue.key}/links/${l.id}`, { method: 'DELETE' }), ['issue'])}>{t('common.remove')}</Button>}</td>
                  </tr>
                ))}
                {extras.remoteLinks.map((l) => (
                  <tr key={`r${l.id}`}>
                    <td className="muted">{t('issue.remoteLink')}</td>
                    <td colSpan={2}><a href={l.url} target="_blank" rel="noopener noreferrer">{l.title}</a></td>
                    <td>{can('edit') && <Button size="small" theme="borderless" type="danger" onClick={() => act(() => api(`/issues/${issue.key}/remote-links/${l.id}`, { method: 'DELETE' }), ['issue'])}>{t('common.remove')}</Button>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {can('edit') && <LinkForm issue={issue} lookups={lookups} />}
          </Card>
          <Activity view={view} lookups={lookups} commentFocus={commentFocus} />
        </div>
        <aside className="issue-side">
          <Card title={t('issue.people')}>
            <Facts rows={[
              [t('field.assigneeId'), issue.assigneeName],
              [t('field.reporterId'), issue.reporterName],
              [t('issue.watchers'), <span className="row">{extras.watchers}<Button size="small" theme="borderless" onClick={() => toggle('watch', !extras.watching)}>{extras.watching ? t('issue.unwatch') : t('issue.watch')}</Button></span>],
              [t('issue.votes'), <span className="row">{extras.votes}{issue.reporterId !== me?.id && <Button size="small" theme="borderless" onClick={() => toggle('vote', !extras.voted)}>{extras.voted ? t('issue.unvote') : t('issue.vote')}</Button>}</span>],
            ]} />
          </Card>
          <Card title={t('issue.dates')}>
            <Facts rows={[[t('field.duedate'), issue.duedate], [t('field.created'), formatTime(issue.createdAt)], [t('field.updated'), formatTime(issue.updatedAt)]]} />
          </Card>
          <Card title={t('issue.timeTracking')}>
            <Facts rows={[[t('field.originalEstimate'), formatDuration(issue.originalEstimate)], [t('field.remainingEstimate'), formatDuration(issue.remainingEstimate)], [t('issue.timeSpent'), issue.timeSpent ? formatDuration(issue.timeSpent) : '']]} />
          </Card>
        </aside>
      </div>

      {editing && <EditIssueModal issue={issue} onClose={() => setEditing(false)} />}
      {subtask && <CreateIssueModal projectKey={issue.projectKey} parent={{ id: issue.id, key: issue.key }} onClose={() => { setSubtask(false); query.refetch().catch(showError) }} />}
      <Modal title={t('issue.assign')} visible={assigning} onCancel={() => setAssigning(false)} footer={null}>
        {assigning && <div style={{ paddingBottom: 24 }}><UserSelect testId="assign-user" autoFocus value={issue.assigneeId} selectedName={issue.assigneeName} onChange={(id) => { setAssigning(false); assign(id) }} /></div>}
      </Modal>
    </div>
  )
}
