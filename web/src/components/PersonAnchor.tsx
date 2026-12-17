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
