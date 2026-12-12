import { useEffect, useRef, type ReactNode } from 'react'
import { Link, NavLink, Navigate, Outlet, useLocation } from 'react-router-dom'
import { Bell, House, Settings, User, Users, UsersRound } from 'lucide-react'
import { cx, displayName } from '../lib/format'
import { useViewer } from '../lib/viewer'
import { Avatar, Button, Spinner } from './ui'

// public/icon-*.png are scaled-down copies of Atoll.png at the repository root.
export function Mark({ size = 28 }: { size?: number }) {
  return <img src="/icon-192.png" alt="" width={size} height={size} style={{ borderRadius: size * 0.26 }} className="shrink-0" />
}

// also: paths that belong to a section without sitting under its address.
const nav = [
  { to: '/home', label: 'Home', icon: House, also: [] as string[] },
  { to: '/notifications', label: 'Notifications', icon: Bell, also: [] },
  { to: '/groups', label: 'Groups', icon: UsersRound, also: ['/group', '/g/'] },
  { to: '/people', label: 'People', icon: Users, also: ['/person'] },
  { to: '/', label: 'Profile', icon: User, also: [] },
  { to: '/settings', label: 'Settings', icon: Settings, also: [] },
]

function useActive() {
  const { pathname } = useLocation()
  return (item: (typeof nav)[number]) =>
    item.to === '/' ? pathname === '/' : pathname === item.to || item.also.some((prefix) => pathname.startsWith(prefix))
}

export function OwnerLayout() {
  const viewer = useViewer()
  const location = useLocation()
  const active = useActive()
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [location.pathname, location.search])

  return (
    <div className="mx-auto flex max-w-[940px]">
      <aside className="sticky top-0 hidden h-dvh w-60 shrink-0 flex-col px-3 py-4 md:flex">
        <Link to="/home" className="mb-4 flex items-center gap-2.5 px-3 py-1.5">
          <Mark />
          <span className="text-lg font-semibold tracking-tight">Atoll</span>
        </Link>
        <nav className="flex flex-col gap-0.5">
          {nav.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.to === '/'}
              className={cx(
                'flex h-11 items-center gap-3.5 rounded-full px-3.5 text-[15.5px] transition-colors',
                active(item) ? 'bg-accent-soft font-semibold text-accent' : 'text-ink hover:bg-sunken',
              )}
            >
              <span className="relative">
                <item.icon className="size-5" strokeWidth={1.9} />
                {item.to === '/notifications' && viewer.unread > 0 && (
                  <span className="absolute -top-1.5 -right-2 flex h-4 min-w-4 items-center justify-center rounded-full bg-accent px-1 text-[10px] font-bold text-on-accent">
                    {viewer.unread > 99 ? '99+' : viewer.unread}
                  </span>
                )}
              </span>
              {item.label}
            </NavLink>
          ))}
        </nav>
        <Link to="/" className="mt-auto flex items-center gap-2.5 rounded-full px-2.5 py-2 transition-colors hover:bg-sunken">
          <Avatar person={viewer.profile} size={36} />
          <span className="min-w-0">
            <span className="block truncate text-sm font-semibold">{displayName(viewer.profile)}</span>
            <span className="block truncate text-[13px] text-muted">@{viewer.domain}</span>
          </span>
        </Link>
      </aside>

      <main className="min-h-dvh w-full min-w-0 border-line bg-surface pb-20 md:max-w-[640px] md:border-x md:pb-10">
        <Outlet />
      </main>

      <nav className="fixed inset-x-0 bottom-0 z-30 flex border-t border-line bg-surface/92 pb-[env(safe-area-inset-bottom)] backdrop-blur-md md:hidden">
        {nav.map((item) => (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.to === '/'}
            aria-label={item.label}
            className={cx('flex h-13 flex-1 items-center justify-center', active(item) ? 'text-accent' : 'text-muted')}
          >
            <span className="relative">
              <item.icon className="size-[22px]" strokeWidth={1.9} />
              {item.to === '/notifications' && viewer.unread > 0 && <span className="absolute -top-0.5 -right-1 size-2 rounded-full bg-accent" />}
            </span>
          </NavLink>
        ))}
      </nav>
    </div>
  )
}

export function VisitorLayout() {
  const viewer = useViewer()
  return (
    <div className="mx-auto min-h-dvh max-w-[640px] border-line bg-surface sm:border-x">
      <Outlet />
      <footer className="flex items-center justify-between border-t border-line px-4 py-5 text-[13px] text-muted">
        <span className="inline-flex items-center gap-2">
          <Mark size={18} /> Published with Atoll
        </span>
        <Link to="/login" className="hover:text-ink">
          {viewer.domain ? 'Owner sign-in' : ''}
        </Link>
      </footer>
    </div>
  )
}

// Site pages are shown inside the owner's interface when the owner looks at
// them, and bare to everyone else.
export function SiteLayout() {
  const viewer = useViewer()
  return viewer.owner ? <OwnerLayout /> : <VisitorLayout />
}

export function OwnerOnly() {
  const viewer = useViewer()
  const location = useLocation()
  if (!viewer.owner) {
    return <Navigate to={'/login?next=' + encodeURIComponent(location.pathname + location.search)} replace />
  }
  return <OwnerLayout />
}

// A centred panel for the pages outside both layouts: setup, sign-in, consent.
export function Panel({ children, title, subtitle }: { children: ReactNode; title: string; subtitle?: ReactNode }) {
  return (
    <div className="flex min-h-dvh items-center justify-center px-4 py-10">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex flex-col items-center text-center">
          <Mark size={48} />
          <h1 className="mt-5 text-2xl font-semibold tracking-tight">{title}</h1>
          {subtitle && <p className="mt-2 text-[15px] text-muted">{subtitle}</p>}
        </div>
        <div className="rounded-3xl border border-line bg-surface p-6 shadow-sm">{children}</div>
      </div>
    </div>
  )
}

// LoadMore asks for the next page when it scrolls into view, and offers a
// button in case it never does.
export function LoadMore({ hasMore, loading, onLoad }: { hasMore: boolean; loading: boolean; onLoad: () => void }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = ref.current
    if (!el || !hasMore || loading) return
    const observer = new IntersectionObserver((entries) => entries[0].isIntersecting && onLoad(), { rootMargin: '600px' })
    observer.observe(el)
    return () => observer.disconnect()
  }, [hasMore, loading, onLoad])
  if (!hasMore) return null
  return (
    <div ref={ref} className="flex justify-center py-6">
      {loading ? (
        <Spinner />
      ) : (
        <Button size="sm" onClick={onLoad}>
          Show more
        </Button>
      )}
    </div>
  )
}
