import { Banner, Button, Checkbox, Input, Modal, Select, Table, Tag, TextArea } from '@douyinfe/semi-ui-19'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { BulkDialog } from '../components/BulkDialog'
import { UserSelect } from '../components/UserSelect'
import { useT } from '../i18n'
import { api, ApiError } from '../lib/api'
import { errorText, formatTime, useAction, useLookups, useMe, useProjects } from '../lib/hooks'
import { buildJql, emptyBasic, type Basic } from '../lib/jql'
import type { Issue, Named } from '../lib/types'
import { StatusTag } from './Issue'
import type { Group } from './Members'

interface Results { issues: Issue[]; total: number; totalCapped: boolean; next: string }
interface Filter { id: number; ownerId: number; owner: string; name: string; jql: string; sharedAll: boolean; groupIds: number[]; projectIds: number[]; favourite: boolean }

export interface SearchParams { jql?: string; text?: string }

function SaveFilter({ jql, existing, onClose }: { jql: string; existing?: Filter; onClose: () => void }) {
  const { t } = useT()
  const act = useAction()
  const me = useMe().data
  const projects = useProjects().data ?? []
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<Group[]>('/groups') }).data ?? []
  const mine = existing && existing.ownerId === me?.id
  const [form, setForm] = useState({
    name: mine ? existing.name : '', sharedAll: mine ? existing.sharedAll : false,
    groupIds: mine ? existing.groupIds : [], projectIds: mine ? existing.projectIds : [],
  })
  return (
    <Modal title={t('search.saveFilter')} visible onCancel={onClose} okText={t('common.save')} cancelText={t('common.cancel')} okButtonProps={{ disabled: !form.name.trim() }}
      onOk={async () => { if (await act(() => api(mine ? `/filters/${existing.id}` : '/filters', { method: mine ? 'PUT' : 'POST', body: { ...form, jql } }), ['filters'])) onClose() }}>
      <div className="stack">
        <Input aria-label={t('search.filterName')} placeholder={t('search.filterName')} value={form.name} onChange={(name) => setForm({ ...form, name })} />
        <Checkbox checked={form.sharedAll} onChange={(e) => setForm({ ...form, sharedAll: !!e.target.checked })}>{t('search.shareAll')}</Checkbox>
        <Select multiple style={{ width: '100%' }} placeholder={t('search.shareGroups')} value={form.groupIds} optionList={groups.map((g) => ({ value: g.id, label: g.name }))} onChange={(v) => setForm({ ...form, groupIds: v as number[] })} />
        <Select multiple style={{ width: '100%' }} placeholder={t('search.shareProjects')} value={form.projectIds} optionList={projects.map((p) => ({ value: p.id, label: p.name }))} onChange={(v) => setForm({ ...form, projectIds: v as number[] })} />
      </div>
    </Modal>
  )
}

function BasicForm({ value, onChange, onSubmit }: { value: Basic; onChange: (b: Basic) => void; onSubmit: (b: Basic) => void }) {
  const { t } = useT()
  const projects = useProjects().data ?? []
  const lookups = useLookups().data
  const types = useQuery({
    queryKey: ['type-names', projects.map((p) => p.key)],
    queryFn: async () => [...new Set((await Promise.all(projects.map((p) => api<{ types: Named[] }>(`/projects/${p.key}/config`)))).flatMap((c) => c.types.map((x) => x.name)))],
    enabled: projects.length > 0,
  }).data ?? []
  const [assigneeId, setAssigneeId] = useState<number | null>(null)
  const set = (change: Partial<Basic>) => { const next = { ...value, ...change }; onChange(next); return next }
  const multi = (key: 'project' | 'type' | 'status', options: { value: string; label: string }[]) => (
    <div data-testid={`basic-${key}`}>
      <Select multiple maxTagCount={2} style={{ width: 220 }} placeholder={t(`field.${key}` as 'field.project')} value={value[key]} optionList={options}
        onChange={(v) => onSubmit(set({ [key]: v as string[] }))} />
    </div>
  )
  return (
    <form className="row" onSubmit={(e) => { e.preventDefault(); onSubmit(value) }}>
      {multi('project', projects.map((p) => ({ value: p.key, label: p.name })))}
      {multi('type', types.map((x) => ({ value: x, label: x })))}
      {multi('status', (lookups?.statuses ?? []).map((s) => ({ value: s.name, label: s.name })))}
      <div style={{ width: 220 }}>
        <UserSelect testId="basic-assignee" value={assigneeId} onChange={(id, user) => { setAssigneeId(id); onSubmit(set({ assignee: user?.username ?? null })) }} />
      </div>
      <Input aria-label={t('search.text')} placeholder={t('search.text')} style={{ width: 220 }} value={value.text} onChange={(text) => set({ text })} />
      <Button htmlType="submit" theme="solid">{t('search.run')}</Button>
    </form>
  )
}

export default function Search() {
  const { t } = useT()
  const params = useSearch({ strict: false }) as SearchParams
  const navigate = useNavigate()
  const act = useAction()
  const me = useMe().data
  const [advanced, setAdvanced] = useState(!!params.jql)
  const [basic, setBasic] = useState<Basic>({ ...emptyBasic, text: params.text ?? '' })
  const [draft, setDraft] = useState(params.jql ?? '')
  const [saving, setSaving] = useState(false)
  const [current, setCurrent] = useState<number>()
  const [chosen, setChosen] = useState<string[]>([])
  const [bulk, setBulk] = useState(false)
  useEffect(() => setChosen([]), [params.jql, params.text])
  const jql = params.jql ?? buildJql({ ...emptyBasic, text: params.text ?? '' })

  useEffect(() => {
    if (params.text !== undefined) { setBasic({ ...emptyBasic, text: params.text }); setAdvanced(false) }
    if (params.jql !== undefined) setDraft(params.jql)
  }, [params.jql, params.text])

  const results = useInfiniteQuery({
    queryKey: ['search', jql],
    queryFn: ({ pageParam }) => api<Results>('/search', { body: { jql, cursor: pageParam, pageSize: 50 } }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    staleTime: 0,
  })
  // 查詢字串沒變時，再按一次仍要重新查詢
  const run = (next: string) => (next === jql && params.jql !== undefined ? results.refetch() : navigate({ to: '/search', search: { jql: next } }))
  const filters = useQuery({ queryKey: ['filters'], queryFn: () => api<Filter[]>('/filters') }).data ?? []
  const first = results.data?.pages[0]
  const rows = results.data?.pages.flatMap((p) => p.issues) ?? []
  const unavailable = results.error instanceof ApiError && results.error.code === 'search_unavailable'
  const selected = filters.find((f) => f.id === current)

  return (
    <div className="search-layout">
      <section className="card filters" aria-label={t('search.filters')}>
        <h3>{t('search.filters')}</h3>
        {[...filters].sort((a, b) => Number(b.favourite) - Number(a.favourite)).map((f) => (
          <div key={f.id} className={f.id === current ? 'filter active' : 'filter'}>
            <button className="star" aria-label={`${t('search.favourite')} ${f.name}`} aria-pressed={f.favourite}
              onClick={() => act(() => api(`/filters/${f.id}/favourite`, { method: f.favourite ? 'DELETE' : 'PUT' }), ['filters'])}>{f.favourite ? '★' : '☆'}</button>
            <button className="name" title={`${f.owner}：${f.jql}`} onClick={() => { setCurrent(f.id); setAdvanced(true); run(f.jql) }}>{f.name}</button>
            {(f.ownerId === me?.id || me?.isAdmin) && <button className="star" aria-label={`${t('common.remove')} ${f.name}`}
              onClick={() => Modal.confirm({ title: t('search.deleteFilter', { name: f.name }), okText: t('common.remove'), cancelText: t('common.cancel'), onOk: async () => { await act(() => api(`/filters/${f.id}`, { method: 'DELETE' }), ['filters']) } })}>×</button>}
          </div>
        ))}
        {filters.length === 0 && <p className="muted">{t('common.none')}</p>}
      </section>
      <div className="search-main">
        <div className="card">
          {advanced ? (
            <form className="stack" onSubmit={(e) => { e.preventDefault(); run(draft) }}>
              <TextArea aria-label="JQL" autosize rows={2} value={draft} onChange={setDraft}
                onEnterPress={(e) => { if (!e.shiftKey) { e.preventDefault(); run(draft) } }} />
              <div className="row"><Button htmlType="submit" theme="solid">{t('search.run')}</Button></div>
            </form>
          ) : (
            <BasicForm value={basic} onChange={setBasic} onSubmit={(b) => run(buildJql(b))} />
          )}
          <div className="row" style={{ marginTop: 8 }}>
            <Button theme="borderless" onClick={() => { if (!advanced) setDraft(jql); setAdvanced(!advanced) }}>{advanced ? t('search.basic') : t('search.advanced')}</Button>
            <Button theme="borderless" onClick={() => setSaving(true)}>{t('search.saveFilter')}</Button>
          </div>
        </div>
        {unavailable ? (
          <Banner type="danger" closeIcon={null} description={t('error.search_unavailable')} />
        ) : results.error ? (
          <Banner type="warning" closeIcon={null} description={errorText(results.error)} />
        ) : (
          <div className="card">
            <div className="row" style={{ justifyContent: 'space-between' }}>
              <p className="muted" data-testid="total">{first ? t('search.total', { count: first.totalCapped ? `${first.total}+` : first.total }) : t('common.loading')}</p>
              <div className="row">
                {chosen.length > 0 && <Button theme="solid" onClick={() => setBulk(true)}>{t('bulk.open', { count: chosen.length })}</Button>}
                {rows.length > 0 && <a href={`/api/search/export?jql=${encodeURIComponent(jql)}`} download>{t('search.export')}</a>}
              </div>
            </div>
            <Table rowKey="key" pagination={false} size="small" dataSource={rows} scroll={{ x: 1010 }}
              rowSelection={{ selectedRowKeys: chosen, onChange: (keys) => setChosen((keys ?? []).map(String)) }} empty={t('common.none')} columns={[
              { title: t('field.key'), dataIndex: 'key', width: 120, render: (key: string) => <Link to="/browse/$key" params={{ key }}>{key}</Link> },
              { title: t('field.summary'), dataIndex: 'summary', width: 300, render: (v: string, i: Issue) => <>{v}{i.voided && <Tag color="red">{t('issue.voided')}</Tag>}</> },
              { title: t('field.type'), dataIndex: 'typeName', width: 100 },
              { title: t('field.status'), width: 110, render: (_: unknown, i: Issue) => <StatusTag issue={i} /> },
              { title: t('field.priorityId'), dataIndex: 'priorityName', width: 90 },
              { title: t('field.assigneeId'), dataIndex: 'assigneeName', width: 120 },
              { title: t('field.updated'), dataIndex: 'updatedAt', width: 170, render: (v: string) => formatTime(v) },
            ]} />
            {results.hasNextPage && <Button style={{ marginTop: 12 }} loading={results.isFetchingNextPage} onClick={() => results.fetchNextPage()}>{t('search.more')}</Button>}
          </div>
        )}
      </div>
      {bulk && <BulkDialog keys={chosen} onClose={() => { setBulk(false); setChosen([]); results.refetch() }} />}
      {saving && <SaveFilter jql={jql} existing={selected} onClose={() => setSaving(false)} />}
    </div>
  )
}
