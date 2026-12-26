import { createContext, useCallback, useContext, useEffect, useMemo, useState, type MouseEvent, type ReactNode } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { collectionPath, groupPath, itemPath, personPath } from './format'
import { useViewer } from './viewer'

// Where a post opens: on its own page, or in the right column beside what is
// being read.
interface Side {
  // Whether there is room for a right column at all.
  wide: boolean
  enabled: boolean
  setEnabled: (on: boolean) => void
}

const SideContext = createContext<Side>({ wide: false, enabled: false, setEnabled: () => {} })

const storageKey = 'atoll.side'

// The width at which the right column appears; keep it equal to --breakpoint-wide in index.css.
const wideQuery = '(min-width: 1080px)'

export function SideProvider({ children }: { children: ReactNode }) {
  const { owner } = useViewer()
  const [roomy, setRoomy] = useState(() => window.matchMedia(wideQuery).matches)
  const [enabled, set] = useState(() => {
    try {
      return localStorage.getItem(storageKey) === 'on'
    } catch {
      return false
    }
  })
  useEffect(() => {
    const query = window.matchMedia(wideQuery)
    const onChange = () => setRoomy(query.matches)
    query.addEventListener('change', onChange)
    return () => query.removeEventListener('change', onChange)
  }, [])
  const setEnabled = useCallback((on: boolean) => {
    set(on)
    try {
      localStorage.setItem(storageKey, on ? 'on' : 'off')
    } catch {
      // Private browsing: the choice lasts for this visit.
    }
  }, [])
  // Visitors see one person's site, which has no right column.
  const wide = roomy && owner
  const value = useMemo(() => ({ wide, enabled, setEnabled }), [wide, enabled, setEnabled])
  return <SideContext.Provider value={value}>{children}</SideContext.Provider>
}

export function useSide(): Side {
  return useContext(SideContext)
}

// The post open in the right column. It is kept with the history entry, so
// that going back closes it and going elsewhere does not carry it along.
export function useSidePost() {
  const { wide, enabled } = useSide()
  const location = useLocation()
  const navigate = useNavigate()
  const url = wide && enabled ? ((location.state as { side?: string } | null)?.side ?? null) : null
  const here = location.pathname + location.search
  const open = useCallback((next: string | null) => navigate(here, { state: next ? { side: next } : null, preventScrollReset: true }), [navigate, here])
  return { url, open }
}

export function useOpenPost() {
  const viewer = useViewer()
  const { wide, enabled } = useSide()
  const navigate = useNavigate()
  const { open } = useSidePost()
  return (url: string) => {
    if (wide && enabled) open(url)
    else navigate(itemPath(url, viewer.baseURL))
  }
}

// PostLink is a link to a post that opens where posts currently open.
export function PostLink({ url, children, label, ...rest }: { url: string; children?: ReactNode; label?: string; className?: string; title?: string; 'data-stop'?: boolean }) {
  const viewer = useViewer()
  const open = useOpenPost()
  const onClick = (event: MouseEvent) => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    open(url)
  }
  const path = itemPath(url, viewer.baseURL)
  if (!path.startsWith('/')) {
    // Not a post but a page elsewhere, which a post can refer to as well.
    return (
      <a href={url} target="_blank" rel="noopener noreferrer" aria-label={label} {...rest}>
        {children}
      </a>
    )
  }
  return (
    <Link to={path} onClick={onClick} aria-label={label} {...rest}>
      {children}
    </Link>
  )
}

// useContentLinks opens the links in a post's text that the server marked as
// leading to Atoll (data-atoll) within the interface, like any other link to
// a person, post, group or collection. A visitor can only be shown the owner's own, so
// links to other instances take them to those sites.
export function useContentLinks() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const open = useOpenPost()
  return (event: MouseEvent) => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    const link = (event.target as Element).closest<HTMLAnchorElement>('a[data-atoll]')
    if (!link) return
    const self = link.host === viewer.domain
    if (!self && !viewer.owner) return
    event.preventDefault()
    switch (link.dataset.atoll) {
      case 'person':
        return navigate(self ? viewer.profilePath : personPath(link.host))
      case 'group':
        return navigate(groupPath(link.href, viewer.baseURL))
      case 'collection':
        return navigate(collectionPath(link.href, viewer.baseURL))
      default:
        return open(link.href)
    }
  }
}
