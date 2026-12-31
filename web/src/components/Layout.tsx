import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, NavLink, Navigate, Outlet, useLocation } from 'react-router-dom'
import { Bell, ChartColumn, CircleArrowUp, Compass, Ellipsis, Rows3, Settings, Users, UsersRound } from 'lucide-react'
import { cx, displayName, inGroups } from '../lib/format'
import { t } from '../lib/i18n'
import { useSide } from '../lib/side'
import type { Person } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { VisitorLanguage } from './Language'
import { SideColumn } from './SideColumn'
import { UpdateDialog } from './Update'
import { Avatar, Button, Popover, Spinner, useKeyboard, usePageTitle } from './ui'

// The files in public/ are scaled-down copies of Atoll.png at the repository
// root. icon-64 and mark-192 have rounded corners, the others get them where
// they are shown.
export function Mark({ size = 28 }: { size?: number }) {
  return <img src="/icon-192.png" alt="" width={size} height={size} style={{ borderRadius: size * 0.26 }} className="shrink-0" />
}

const nav = [
  { to: '/timeline', label: 'timeline', icon: Rows3 },
  { to: '/notifications', label: 'notifications', icon: Bell },
  { to: '/groups', label: 'groups', icon: UsersRound },
  { to: '/people', label: 'people', icon: Users },
  // The owner's own page, shown with their avatar and name.
  { to: '/', label: undefined, icon: undefined },
  { to: '/discover', label: 'discover', icon: Compass },
  { to: '/insights', label: 'insights', icon: ChartColumn },
  { to: '/settings', label: 'settings', icon: Settings },
] as const

// The bar on phones has its own order; the rest is behind its last button.
const bar = ['/timeline', '/groups', '/', '/notifications'].map((to) => nav.find((item) => item.to === to)!)
const more = nav.filter((item) => !bar.includes(item))

function navTarget(item: (typeof nav)[number], profilePath: string): string {
  return item.icon ? item.to : profilePath
}

function useActive() {
  const viewer = useViewer()
  const { pathname } = useLocation()
  const section = inGroups(pathname) ? '/groups' : /^\/people\/[^/]+\/posts\//.test(pathname) ? '' : pathname
  return (item: (typeof nav)[number]) => {
    const to = navTarget(item, viewer.profilePath)
    return section === to || (item.icon !== undefined && section.startsWith(to + '/'))
  }
}

function NavIcon({ item, size }: { item: (typeof nav)[number]; size: number }) {
  const viewer = useViewer()
  if (!item.icon) return <Avatar person={viewer.profile} size={size + 5} />
  return <item.icon style={{ width: size, height: size }} strokeWidth={1.9} />
}

export function OwnerLayout() {
  const viewer = useViewer()
  const location = useLocation()
  const active = useActive()
  const { wide, enabled } = useSide()
  const split = wide && enabled
  const [updating, setUpdating] = useState(false)
  const typing = useKeyboard()
  useEffect(() => {
    if (!location.hash) window.scrollTo(0, 0)
  }, [location.pathname, location.search])

  const unread = viewer.unread > 99 ? '99+' : viewer.unread
  return (
    <div className={cx('mx-auto flex justify-center', split && 'max-w-[1760px]')}>
      <aside className="sticky top-0 hidden h-dvh w-18 shrink-0 flex-col px-3 py-4 md:flex full:w-57">
        <Link to="/timeline" aria-label="Atoll" className="mb-3 flex items-center justify-center gap-2.5 py-1.5 full:justify-start full:px-2.5">
          <Mark />
          <span className="hidden text-lg font-semibold tracking-tight full:inline">Atoll</span>
        </Link>
        <nav className="flex flex-col gap-0.5">
          {nav.map((item) => {
            const to = navTarget(item, viewer.profilePath)
            const label = item.label ? t.nav[item.label] : displayName(viewer.profile)
            return (
              <NavLink
                key={item.to}
                to={to}
                end={!item.icon}
                title={label}
                className={cx(
                  'flex h-11 items-center justify-center gap-3.5 rounded-full text-[15.5px] transition-colors full:justify-start full:px-3.5',
                  active(item) ? 'bg-accent-soft font-medium text-accent' : 'text-ink hover:bg-sunken',
                )}
              >
                {/* The avatar is 5px wider than the icons; the margin keeps the labels aligned. */}
                <span className={cx('relative flex shrink-0', !item.icon && '-mx-[2.5px]')}>
                  <NavIcon item={item} size={20} />
                  {item.to === '/notifications' && viewer.unread > 0 && <span className="absolute -top-0.5 -right-1 size-2 rounded-full bg-accent full:hidden" />}
                </span>
                <span className="hidden min-w-0 flex-1 truncate full:inline">{label}</span>
                {item.to === '/notifications' && viewer.unread > 0 && <span className="hidden text-[13px] font-semibold text-accent full:inline">{unread}</span>}
              </NavLink>
            )
          })}
        </nav>
        {viewer.update && (
          <button
            type="button"
            onClick={() => setUpdating(true)}
            title={t.update.available(viewer.update)}
            className="mt-0.5 flex h-11 items-center justify-center gap-3.5 rounded-full text-[14px] text-muted transition-colors hover:bg-sunken full:justify-start full:px-3.5"
          >
            <CircleArrowUp className="size-5 shrink-0 text-accent" strokeWidth={1.9} />
            <span className="hidden min-w-0 truncate full:inline">{t.nav.newVersion(viewer.update)}</span>
          </button>
        )}
        <UpdateDialog open={updating} onClose={() => setUpdating(false)} />
      </aside>

      <main className={cx('min-h-dvh w-full min-w-0 border-line bg-surface pb-20 md:border-x md:pb-10', split ? 'flex-1 basis-0' : 'md:max-w-150')}>
        <Outlet />
      </main>

      {wide && (
        <aside className={cx('sticky top-0 h-dvh shrink-0 overflow-y-auto', split ? 'min-w-0 flex-1 basis-0 border-r border-line' : 'w-85')}>
          <SideColumn />
        </aside>
      )}

      {/* iOS can lift the bar above the keyboard, over what is being written. */}
      <nav className={cx('fixed inset-x-0 bottom-0 z-30 flex border-t border-line bg-surface/92 pb-[env(safe-area-inset-bottom)] backdrop-blur-md md:hidden', typing && 'hidden')}>
        {bar.map((item) => (
          <NavLink
            key={item.to}
            to={navTarget(item, viewer.profilePath)}
            end={!item.icon}
            aria-label={item.label ? t.nav[item.label] : displayName(viewer.profile)}
            className={cx('flex h-13 flex-1 items-center justify-center', active(item) ? 'text-accent' : 'text-muted')}
          >
            <span className={cx('relative flex', !item.icon && active(item) && 'rounded-full ring-2 ring-accent ring-offset-2 ring-offset-surface')}>
              <NavIcon item={item} size={22} />
              {item.to === '/notifications' && viewer.unread > 0 && <span className="absolute -top-0.5 -right-1 size-2 rounded-full bg-accent" />}
            </span>
          </NavLink>
        ))}
        <MoreNav />
      </nav>
    </div>
  )
}

function MoreNav() {
  const viewer = useViewer()
  const active = useActive()
  const button = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const [updating, setUpdating] = useState(false)
  const close = useCallback(() => setOpen(false), [])
  return (
    <>
      <button
        ref={button}
        type="button"
        aria-label={t.common.more}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={cx('flex h-13 flex-1 items-center justify-center', open || more.some(active) ? 'text-accent' : 'text-muted')}
      >
        <Ellipsis className="size-5.5" strokeWidth={1.9} />
      </button>
      {open && button.current && (
        <Popover anchor={button.current} onClose={close} label={t.common.more} className="animate-rise min-w-48 overflow-hidden py-1.5">
          {more.map((item) => (
            <NavLink key={item.to} to={item.to} onClick={close} className={cx('flex items-center gap-3 px-4 py-2.5 text-[15px]', active(item) ? 'font-medium text-accent' : 'text-ink')}>
              <NavIcon item={item} size={19} />
              {item.label && t.nav[item.label]}
            </NavLink>
          ))}
          {viewer.update && (
            <button
              type="button"
              onClick={() => {
                close()
                setUpdating(true)
              }}
              className="flex w-full items-center gap-3 px-4 py-2.5 text-[15px] text-accent"
            >
              <CircleArrowUp size={19} strokeWidth={1.9} />
              {t.update.versionAvailable(viewer.update)}
            </button>
          )}
        </Popover>
      )}
      <UpdateDialog open={updating} onClose={() => setUpdating(false)} />
    </>
  )
}

export function VisitorLayout() {
  const viewer = useViewer()
  return (
    <div className="mx-auto min-h-dvh max-w-[640px] border-line bg-surface sm:border-x">
      <Outlet />
      <footer className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-t border-line px-4 py-4 text-[13px] text-muted">
        <span className="inline-flex items-center gap-2">
          <Mark size={18} />
          <span>
            {t.nav.publishedWith(
              <a href="https://atoll.land/" className="font-medium text-soft hover:text-ink hover:underline">
                Atoll
              </a>,
            )}
          </span>
        </span>
        <span className="inline-flex items-center gap-4">
          <VisitorLanguage />
          <Link to="/login" className="hover:text-ink">
            {viewer.domain ? t.nav.ownerSignIn : ''}
          </Link>
        </span>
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
// person is whose instance it is, where that matters more than that it is Atoll.
export function Panel({ children, person, title, subtitle }: { children: ReactNode; person?: Person; title: string; subtitle?: ReactNode }) {
  usePageTitle(title)
  return (
    <div className="flex min-h-dvh items-center justify-center px-4 py-10">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex flex-col items-center text-center">
          {person ? <Avatar person={person} size={64} /> : <Mark size={48} />}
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
          {t.common.showMore}
        </Button>
      )}
    </div>
  )
}
