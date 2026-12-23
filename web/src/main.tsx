import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, Link, Outlet, RouterProvider } from '@tanstack/react-router'
import { createContext, StrictMode, useContext } from 'react'
import { createRoot } from 'react-dom/client'
import { api, setCsrf, type Session, type User } from './api'
import './index.css'
import { Combos } from './pages/combos'
import { Keys } from './pages/keys'
import { Login } from './pages/login'
import { Logs, Profile, QuotaPage, Users } from './pages/misc'
import { Providers } from './pages/providers'
import { Usage } from './pages/usage'

const UserContext = createContext<User>(null!)
export const useUser = () => useContext(UserContext)

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 5_000 } } })

const nav = [
  { to: '/', label: 'Endpoint & Keys' },
  { to: '/providers', label: 'Providers', admin: true },
  { to: '/combos', label: 'Combos & Aliases', admin: true },
  { to: '/usage', label: 'Usage' },
  { to: '/quota', label: 'Quota', admin: true },
  { to: '/users', label: 'Users', admin: true },
  { to: '/logs', label: 'Logs', admin: true },
  { to: '/profile', label: 'Profile' },
]

function Layout() {
  const me = useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      const s = await api<Session>('GET', '/auth/me')
      setCsrf(s.csrf_token)
      return s.user!
    },
  })
  if (me.isPending) return null
  if (!me.data) return <Login />
  const admin = me.data.role === 'admin'
  return (
    <UserContext.Provider value={me.data}>
      <div className="mx-auto flex max-w-6xl flex-col gap-4 p-4 md:flex-row">
        <nav className="flex shrink-0 flex-wrap gap-1 md:w-44 md:flex-col">
          <p className="w-full px-2 pb-2 font-semibold">ai-gateway</p>
          {nav.filter((n) => admin || !n.admin).map((n) => (
            <Link key={n.to} to={n.to} className="rounded-md px-2 py-1.5 hover:bg-zinc-200 dark:hover:bg-zinc-800"
              activeProps={{ className: 'bg-zinc-200 font-medium dark:bg-zinc-800' }}>{n.label}</Link>
          ))}
          <button className="btn mt-2" onClick={async () => { await api('POST', '/auth/logout', {}); location.href = '/' }}>Keluar</button>
        </nav>
        <main className="min-w-0 flex-1"><Outlet /></main>
      </div>
    </UserContext.Provider>
  )
}

const root = createRootRoute({ component: Layout, notFoundComponent: () => <p>Halaman tidak ditemukan.</p> })
const route = (path: string, component: () => React.ReactNode) => createRoute({ getParentRoute: () => root, path, component })
const router = createRouter({
  routeTree: root.addChildren([
    route('/', Keys), route('/providers', Providers), route('/combos', Combos), route('/usage', Usage),
    route('/quota', QuotaPage), route('/users', Users), route('/logs', Logs), route('/profile', Profile),
  ]),
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
