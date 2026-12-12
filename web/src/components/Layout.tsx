import { useEffect, useRef, type ReactNode } from 'react'
import { Link, NavLink, Navigate, Outlet, useLocation } from 'react-router-dom'
import { Bell, House, Settings, Users, UsersRound } from 'lucide-react'
import { cx, displayName } from '../lib/format'
import { useSide } from '../lib/side'
import { useViewer } from '../lib/viewer'
import { SideColumn } from './SideColumn'
import { Avatar, Button, Spinner } from './ui'

// public/icon-*.png are scaled-down copies of Atoll.png at the repository root.
export function Mark({ size = 28 }: { size?: number }) {
  return <img src="/icon-192.png" alt="" width={size} height={size} style={{ borderRadius: size * 0.26 }} className="shrink-0" />
}

// also: paths that belong to a section without sitting under its address.
const nav = [
  { to: '/home', label: 'Home', icon: House, also: [] as string[] },
  { to: '/notifications', label: 'Notifications', icon: Bell, also: [] },
  { to: '/groups', label: 'Groups', icon: UsersRound, also: ['/group', '/groups/', '/g/'] },
  { to: '/people', label: 'People', icon: Users, also: ['/person'] },
  // The owner's own page, shown with their avatar and name.
  { to: '/', label: undefined, icon: undefined, also: [] },
  { to: '/settings', label: 'Settings', icon: Settings, also: [] },
]

function useActive() {
  const { pathname } = useLocation()
  return (item: (typeof nav)[number]) =>
    item.to === '/' ? pathname === '/' : pathname === item.to || item.also.some((prefix) => pathname.startsWith(prefix))
}

function NavIcon({ item, size }: { item: (typeof nav)[number]; size: number }) {
  const viewer = useViewer()
  if (!item.icon) return <Avatar person={viewer.profile} size={size + 5} className="-mx-[2.5px]" />
  return <item.icon style={{ width: size, height: size }} strokeWidth={1.9} />
}

export function OwnerLayout() {
  const viewer = useViewer()
  const location = useLocation()
  const active = useActive()
  const { wide, enabled } = useSide()
  const split = wide && enabled
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [location.pathname, location.search])

  const unread = viewer.unread > 99 ? '99+' : viewer.unread
  return (
    <div className={cx('mx-auto flex justify-center', split && 'max-w-[1760px]')}>
      <aside className="sticky top-0 hidden h-dvh w-18 shrink-0 flex-col px-3 py-4 md:flex full:w-57">
        <Link to="/home" aria-label="Atoll" className="mb-3 flex items-center justify-center gap-2.5 py-1.5 full:justify-start full:px-2.5">
          <Mark />
          <span className="hidden text-lg font-semibold tracking-tight full:inline">Atoll</span>
        </Link>
        <nav className="flex flex-col gap-0.5">
          {nav.map((item) => {
            const label = item.label ?? displayName(viewer.profile)
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.to === '/'}
                title={label}
                className={cx(
                  'flex h-11 items-center justify-center gap-3.5 rounded-full text-[15.5px] transition-colors full:justify-start full:px-3.5',
                  active(item) ? 'bg-accent-soft font-medium text-accent' : 'text-ink hover:bg-sunken',
                )}
              >
                <span className="relative flex shrink-0">
                  <NavIcon item={item} size={20} />
                  {item.to === '/notifications' && viewer.unread > 0 && <span className="absolute -top-0.5 -right-1 size-2 rounded-full bg-accent full:hidden" />}
                </span>
                <span className="hidden min-w-0 flex-1 truncate full:inline">{label}</span>
                {item.to === '/notifications' && viewer.unread > 0 && <span className="hidden text-[13px] font-semibold text-accent full:inline">{unread}</span>}
              </NavLink>
            )
          })}
        </nav>
      </aside>

      <main className={cx('min-h-dvh w-full min-w-0 border-line bg-surface pb-20 md:border-x md:pb-10', split ? 'flex-1 basis-0' : 'md:max-w-150')}>
        <Outlet />
      </main>

      {wide && (
        <aside className={cx('sticky top-0 h-dvh shrink-0 overflow-y-auto', split ? 'min-w-0 flex-1 basis-0 border-r border-line' : 'w-85')}>
          <SideColumn />
        </aside>
      )}

      <nav className="fixed inset-x-0 bottom-0 z-30 flex border-t border-line bg-surface/92 pb-[env(safe-area-inset-bottom)] backdrop-blur-md md:hidden">
        {nav.map((item) => (
          <NavLink
            key={item.to}
            to={item.to}
            end={item.to === '/'}
            aria-label={item.label ?? displayName(viewer.profile)}
            className={cx('flex h-13 flex-1 items-center justify-center', active(item) ? 'text-accent' : 'text-muted')}
          >
            <span className={cx('relative flex', !item.icon && active(item) && 'rounded-full ring-2 ring-accent ring-offset-2 ring-offset-surface')}>
              <NavIcon item={item} size={22} />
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
