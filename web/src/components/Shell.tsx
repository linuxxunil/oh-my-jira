import { Button, Dropdown, Input, Modal, Popover } from '@douyinfe/semi-ui-19'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import { setLocale, useT, type Locale } from '../i18n'
import { api, ApiError } from '../lib/api'
import { formatTime, useMe, useMeta, useProjects, useShortcut, useShortcutSource } from '../lib/hooks'
import Login from '../pages/Login'
import { CreateIssueModal } from './CreateIssueModal'

function Notifications() {
  const { t } = useT()
  const queries = useQueryClient()
  const data = useQuery({
    queryKey: ['notifications'],
    queryFn: () => api<{ unread: number; items: { id: number; event: string; key: string; summary: string; actor: string | null; at: string; readAt: string | null }[] }>('/notifications'),
    refetchInterval: 30_000,
  }).data
  return (
    <Popover trigger="click" position="bottomRight" onVisibleChange={async (open) => {
      if (!open && data?.unread) {
        await api('/notifications/read', { method: 'POST' })
        queries.invalidateQueries({ queryKey: ['notifications'] })
      }
    }} content={
      <div className="notifications">
        {data?.items.length ? data.items.map((n) => (
          <Link key={n.id} to="/browse/$key" params={{ key: n.key }} className={n.readAt ? 'item' : 'item unread'}>
            <div>{n.actor} {t(`event.${n.event}` as 'event.created')}</div>
            <div>{n.key} {n.summary}</div>
            <div className="muted">{formatTime(n.at)}</div>
          </Link>
        )) : <div className="muted item">{t('common.none')}</div>}
      </div>
    }>
      <Button theme="borderless" type="tertiary" aria-label={t('nav.notifications')}>🔔{data?.unread ? <span className="badge">{data.unread}</span> : null}</Button>
    </Popover>
  )
}

export function Shell() {
  const { t, locale } = useT()
  const meta = useMeta().data
  const me = useMe()
  const queries = useQueryClient()
  const navigate = useNavigate()
  const path = useRouterState({ select: (s) => s.location.pathname })
  const projects = useProjects()
  const [creating, setCreating] = useState(false)
  const [help, setHelp] = useState(false)
  const [quick, setQuick] = useState('')
  const search = useRef<HTMLInputElement>(null)

  useShortcutSource()
  useShortcut('c', () => me.data && setCreating(true))
  useShortcut('/', () => search.current?.focus())
  useShortcut('?', () => setHelp(true))

  // 目前所在專案（由網址推斷）
  const projectKey = /^\/(?:projects\/|browse\/)([A-Z][A-Z0-9_]*)/.exec(path)?.[1]
  const project = projects.data?.find((p) => p.key === projectKey)

  useEffect(() => {
    if (me.data && !localStorage.getItem('ohj.locale')) setLocale(me.data.locale as Locale)
  }, [me.data])

  const changeLocale = () => {
    const next: Locale = locale === 'en' ? 'zh-TW' : 'en'
    setLocale(next)
    if (me.data) api('/me/locale', { method: 'PUT', body: { locale: next } }).catch(() => {})
  }
  const logout = async () => {
    await api('/logout', { method: 'POST' })
    queries.clear()
    location.assign('/')
  }
  const envBar = meta && meta.env !== 'prod' ? <div className={`env-bar env-${meta.env}`}>{t(`env.${meta.env}` as 'env.dev')}</div> : null

  if (me.isLoading) return <main className="page muted">{t('common.loading')}</main>
  if (!me.data) {
    const unauthorized = me.error instanceof ApiError && me.error.status === 401
    return <>{envBar}{unauthorized ? <Login onLogin={() => queries.resetQueries()} /> : <main className="page">{t('error.generic', { code: 'server' })}</main>}</>
  }

  return (
    <>
      {envBar}
      <nav className="topnav">
        <Link to="/" className="brand">{t('app.name')}</Link>
        <Link to="/" className={path === '/' || path.startsWith('/projects') ? 'navlink active' : 'navlink'}>{t('nav.projects')}</Link>
        <Link to="/search" className={path === '/search' ? 'navlink active' : 'navlink'}>{t('nav.issues')}</Link>
        <Link to="/boards" className={path.startsWith('/boards') ? 'navlink active' : 'navlink'}>{t('nav.boards')}</Link>
        <Link to="/structures" className={path.startsWith('/structures') ? 'navlink active' : 'navlink'}>{t('nav.structures')}</Link>
        {me.data.isAdmin && <Link to="/admin" className={path === '/admin' ? 'navlink active' : 'navlink'}>{t('nav.admin')}</Link>}
        {me.data.isAdmin && <Link to="/admin/workflows" className={path === '/admin/workflows' ? 'navlink active' : 'navlink'}>{t('nav.workflows')}</Link>}
        <Button theme="solid" onClick={() => setCreating(true)}>{t('nav.create')}</Button>
        <div className="spacer" />
        <form onSubmit={(e) => {
          e.preventDefault()
          const q = quick.trim()
          if (/^[A-Za-z][A-Za-z0-9_]*-L?\d+$/.test(q)) navigate({ to: '/browse/$key', params: { key: q.toUpperCase() } })
          else if (q) navigate({ to: '/search', search: { text: q } })
          setQuick('')
          search.current?.blur()
        }}>
          <Input ref={search} aria-label={t('nav.search')} placeholder={t('nav.searchHint')} value={quick} onChange={setQuick} style={{ width: 240 }} />
        </form>
        <Notifications />
        <Button theme="borderless" type="tertiary" onClick={changeLocale} aria-label={t('nav.language')}>{locale === 'en' ? '中文' : 'EN'}</Button>
        <Button theme="borderless" type="tertiary" onClick={() => setHelp(true)} aria-label={t('help.title')}>?</Button>
        <Dropdown trigger="click" position="bottomRight" render={
          <Dropdown.Menu>
            <Dropdown.Item onClick={() => navigate({ to: '/profile' })}>{t('nav.profile')}</Dropdown.Item>
            <Dropdown.Item onClick={logout}>{t('nav.logout')}</Dropdown.Item>
          </Dropdown.Menu>
        }>
          <Button theme="borderless" type="tertiary" data-testid="user-menu">{me.data.displayName}</Button>
        </Dropdown>
      </nav>
      <div className="shell">
        <aside className="sidebar">
          {project ? (
            <>
              <div className="title">{project.name}</div>
              <Link to="/projects/$key" params={{ key: project.key }} activeOptions={{ exact: true, includeSearch: false }} activeProps={{ className: 'active' }}>{t('project.overview')}</Link>
              <Link to="/projects/$key/members" params={{ key: project.key }} activeProps={{ className: 'active' }}>{t('project.members')}</Link>
              <Link to="/projects/$key/settings" params={{ key: project.key }} activeProps={{ className: 'active' }}>{t('project.settings')}</Link>
            </>
          ) : (
            <>
              <div className="title">{t('nav.projects')}</div>
              {projects.data?.map((p) => <Link key={p.key} to="/projects/$key" params={{ key: p.key }}>{p.name}</Link>)}
            </>
          )}
        </aside>
        <main className="page"><Outlet /></main>
      </div>
      {creating && <CreateIssueModal projectKey={project?.permissions.includes('create') ? project.key : undefined} onClose={() => setCreating(false)} />}
      <Modal title={t('help.title')} visible={help} onCancel={() => setHelp(false)} footer={null}>
        <table className="grid">
          <tbody>
            {(['c', '/', 'e', 'a', 'i', 'm', '?'] as const).map((k) => (
              <tr key={k}><td><kbd>{k}</kbd></td><td>{t(`help.${k}`)}</td></tr>
            ))}
          </tbody>
        </table>
      </Modal>
    </>
  )
}
