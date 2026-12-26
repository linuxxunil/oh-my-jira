import { LocaleProvider } from '@douyinfe/semi-ui-19'
import en_US from '@douyinfe/semi-ui-19/lib/es/locale/source/en_US'
import zh_TW from '@douyinfe/semi-ui-19/lib/es/locale/source/zh_TW'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, Outlet, RouterProvider } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { useT } from './i18n'

const Spike = lazy(() => import('./pages/Spike'))

const root = createRootRoute({ component: () => <Outlet /> })
const routes = [
  createRoute({ getParentRoute: () => root, path: '/', component: () => <main className="page">oh-my-jira</main> }),
  createRoute({ getParentRoute: () => root, path: '/browse/$key', component: () => <main className="page">issue</main> }),
  createRoute({ getParentRoute: () => root, path: '/_spike', component: () => <Spike /> }),
]
const router = createRouter({ routeTree: root.addChildren(routes) })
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
