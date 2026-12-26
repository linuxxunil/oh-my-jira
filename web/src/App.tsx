import { LocaleProvider } from '@douyinfe/semi-ui-19'
import en_US from '@douyinfe/semi-ui-19/lib/es/locale/source/en_US'
import zh_TW from '@douyinfe/semi-ui-19/lib/es/locale/source/zh_TW'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { Shell } from './components/Shell'
import { useT } from './i18n'
import Admin from './pages/Admin'
import Home from './pages/Home'
import IssuePage from './pages/Issue'
import Members from './pages/Members'
import Profile from './pages/Profile'
import Search, { type SearchParams } from './pages/Search'
import BoardPage from './pages/boards/BoardPage'
import Boards from './pages/boards/Boards'
import Structures from './pages/Structures'
import Versions from './pages/Versions'
import StructureView from './pages/structure/StructureView'
import ProjectPage from './pages/Project'
import Settings from './pages/Settings'
import Workflows from './pages/Workflows'

const Spike = lazy(() => import('./pages/Spike'))

const root = createRootRoute({ component: () => <Outlet /> })
const shell = createRoute({ getParentRoute: () => root, id: 'shell', component: Shell })
const page = <P extends string>(path: P, component: () => React.ReactNode) => createRoute({ getParentRoute: () => shell, path, component })

const router = createRouter({
  routeTree: root.addChildren([
    shell.addChildren([
      page('/', Home),
      page('/projects/$key', ProjectPage),
      page('/projects/$key/members', Members),
      page('/projects/$key/settings', Settings),
      page('/browse/$key', IssuePage),
      page('/admin', Admin),
      page('/admin/workflows', Workflows),
      page('/profile', Profile),
      page('/boards', Boards),
      page('/boards/$id', BoardPage),
      page('/projects/$key/versions', Versions),
      page('/structures', Structures),
      page('/structures/$id', StructureView),
      createRoute({
        getParentRoute: () => shell, path: '/search', component: Search,
        validateSearch: (s: Record<string, unknown>): SearchParams => ({
          ...(typeof s.jql === 'string' ? { jql: s.jql } : {}),
          ...(typeof s.text === 'string' ? { text: s.text } : {}),
        }),
      }),
    ]),
    createRoute({ getParentRoute: () => root, path: '/_spike', component: () => <Spike /> }),
  ]),
})
declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router
  }
}
const queries = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 5_000 } } })

export default function App() {
  const { locale } = useT()
  return (
    <LocaleProvider locale={locale === 'en' ? en_US : zh_TW}>
      <QueryClientProvider client={queries}>
        <Suspense fallback={null}>
          <RouterProvider router={router} />
        </Suspense>
      </QueryClientProvider>
    </LocaleProvider>
  )
}
