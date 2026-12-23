import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { createRootRoute, createRoute, createRouter, Link, Outlet, RouterProvider, useLocation } from '@tanstack/react-router'
import { createContext, StrictMode, useContext, useEffect } from 'react'
import { createRoot } from 'react-dom/client'
import { api, isReady, setCsrf, useGet, type Connection, type Provider, type Session, type User } from './api'
import './index.css'
import { Notices } from './notify'
import { ThemeToggle } from './theme'
import { Brand, Status } from './ui'
import { Combos } from './pages/combos'
import { Keys } from './pages/keys'
import { Login } from './pages/login'
import { Logs, Profile, QuotaPage, Users } from './pages/misc'
import { Providers } from './pages/providers'
import { Usage } from './pages/usage'

const UserContext = createContext<User>(null!)
export const useUser = () => useContext(UserContext)

const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 5_000 } } })

// Grouped by task: who may enter, where requests go, what went through.
const nav = [
  { label: 'Gateway', items: [{ to: '/', label: 'Endpoint & Keys' }, { to: '/usage', label: 'Usage' }] },
  { label: 'Routing', items: [{ to: '/providers', label: 'Providers', admin: true, health: true }, { to: '/combos', label: 'Combos & Aliases', admin: true }, { to: '/quota', label: 'Quota', admin: true }] },
  { label: 'Admin', items: [{ to: '/users', label: 'Users', admin: true }, { to: '/logs', label: 'Logs', admin: true }] },
]
const pageTitles: Record<string, string> = {
  ...Object.fromEntries(nav.flatMap((g) => g.items).map((n) => [n.to, n.label])),
  '/profile': 'Profil',
}

/** Whether every active connection can take a request right now. */
function Health() {
  const conns = useGet<Connection[]>('/connections', 30_000)
  const providers = useGet<Provider[]>('/providers')
  if (!conns.data || !providers.data) return null
  const live = new Set(providers.data.filter((p) => p.is_active).map((p) => p.id))
  const active = conns.data.filter((c) => c.is_active && live.has(c.provider_id))
  const waiting = active.filter((c) => !isReady(c)).length
  if (active.length === 0) return null
  return waiting ? <Status on={false} bad>{waiting} cooldown</Status> : <Status on>siap</Status>
}

const NavLink = ({ to, label, health }: { to: string; label: string; health?: boolean }) => (
  <Link to={to} className="flex min-h-9 items-center justify-between gap-3 whitespace-nowrap hover:text-cream lg:text-[15px]"
    activeProps={{ className: 'font-medium text-bronze hover:!text-bronze' }} inactiveProps={{ className: 'text-muted' }}>
    {label}{health && <span className="text-sm font-normal"><Health /></span>}
  </Link>
)

const Account = ({ name }: { name: string }) => (
  <div className="flex items-center justify-between gap-5">
    <NavLink to="/profile" label={name} />
    <button className="min-h-9 cursor-pointer text-muted hover:text-cream"
      onClick={async () => { await api('POST', '/auth/logout', {}); location.href = '/' }}>Keluar</button>
  </div>
)

function Layout() {
  const me = useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      const s = await api<Session>('GET', '/auth/me')
      setCsrf(s.csrf_token)
      return s.user!
    },
  })
  // The phone nav scrolls sideways; keep the current page in view.
  const path = useLocation({ select: (l) => l.pathname })
  useEffect(() => { document.querySelector('nav [aria-current=page]')?.scrollIntoView({ block: 'nearest', inline: 'center' }) }, [path, me.data])
  useEffect(() => {
    const t = pageTitles[path]
    document.title = me.data && t ? `${t} · dwara` : 'dwara'
  }, [path, me.data])
  if (me.isPending) return null
  if (!me.data) return <Login />
  const admin = me.data.role === 'admin'
  return (
    <UserContext.Provider value={me.data}>
      <div className="lg:flex">
        <aside className="shrink-0 border-b border-line px-4 pt-3 pb-2 md:px-10 lg:sticky lg:top-0 lg:flex lg:h-dvh lg:w-60 lg:flex-col lg:overflow-y-auto lg:border-r lg:border-b-0 lg:px-7 lg:py-9">
          <div className="flex items-center justify-between lg:mb-12">
            <Link to="/" aria-label="dwara, halaman depan"><Brand /></Link>
            <div className="flex items-center gap-2 lg:hidden">
              <ThemeToggle />
              <Account name={me.data.username} />
            </div>
            <div className="hidden lg:block"><ThemeToggle /></div>
          </div>
          <nav aria-label="Utama" className="-mx-4 flex gap-6 overflow-x-auto px-4 [mask-image:linear-gradient(to_right,black_calc(100%-24px),transparent)] md:-mx-10 md:px-10 lg:mx-0 lg:flex-col lg:gap-5 lg:overflow-visible lg:px-0 lg:[mask-image:none]">
            {nav.map((group) => {
              const links = group.items.filter((n) => admin || !('admin' in n && n.admin))
              return links.length > 0 && (
                <div key={group.label} className="flex gap-6 border-r border-line pr-6 last:border-0 last:pr-0 lg:flex-col lg:gap-0.5 lg:border-t lg:border-r-0 lg:pt-5 lg:pr-0 lg:first:border-t-0 lg:first:pt-0">
                  <p className="mb-1.5 hidden text-[11px] font-medium tracking-wider text-muted/65 uppercase lg:block">{group.label}</p>
                  {links.map((n) => <NavLink key={n.to} {...n} />)}
                </div>
              )
            })}
          </nav>
          <div className="mt-auto hidden border-t border-line pt-4 lg:block"><Account name={me.data.username} /></div>
        </aside>
        <main className="min-w-0 flex-1 px-4 pt-8 pb-20 md:px-10 md:pt-12 lg:pt-9"><div className="mx-auto max-w-[84rem]"><Outlet /></div></main>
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
      <Notices />
    </QueryClientProvider>
  </StrictMode>,
)
