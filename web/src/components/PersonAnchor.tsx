import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { personPath, profileURL } from '../lib/format'
import type { Person } from '../lib/types'
import { useViewer } from '../lib/viewer'

// PersonAnchor leads to a person: within the interface for the owner, and to
// their own site for a visitor.
export function PersonAnchor({ person, children, className, label }: { person: Person; children: ReactNode; className?: string; label?: string }) {
  const viewer = useViewer()
  const self = person.domain === viewer.domain
  if (!self && !viewer.owner) {
    return (
      <a href={profileURL(person)} className={className} aria-label={label}>
        {children}
      </a>
    )
  }
  return (
    <Link to={self ? viewer.profilePath : personPath(person.domain)} className={className} aria-label={label}>
      {children}
    </Link>
  )
}

// DomainBesideName gives way before the name in the same row does, and wraps
// out of sight when only a few letters of it would be left.
export function DomainBesideName({ domain }: { domain: string }) {
  return (
    <span className="flex h-[22px] min-w-0 shrink-[9999] flex-wrap overflow-hidden text-[14px] leading-[22px] text-muted before:h-full before:content-['']">
      <span className="max-w-max grow basis-14 truncate">@{domain}</span>
    </span>
  )
}
