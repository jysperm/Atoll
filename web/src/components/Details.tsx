import { useState, type ReactNode } from 'react'
import {
  Check,
  BookOpen,
  Briefcase,
  Building2,
  Cake,
  Clock,
  GraduationCap,
  House,
  Info,
  Languages,
  Link2,
  Lock,
  Mail,
  MapPin,
  UserRound,
  type LucideIcon,
} from 'lucide-react'
import type { PersonDetail } from '../lib/types'
import type { SimpleIcon } from 'simple-icons'
import { cx } from '../lib/format'
import { birthdayText, genderText, languageName, linkParts, localTime } from '../lib/details'

const icons: Record<string, LucideIcon> = {
  'alt-name': UserRound,
  gender: UserRound,
  birthday: Cake,
  location: MapPin,
  hometown: House,
  timezone: Clock,
  'job-title': Briefcase,
  company: Building2,
  school: GraduationCap,
  major: BookOpen,
  language: Languages,
  link: Link2,
}

interface Line {
  key: string
  icon: LucideIcon
  // A site's own icon, shown instead.
  brand?: SimpleIcon
  // On the icon, which begins the line, so that it is clear what it belongs to.
  verified?: boolean
  text: ReactNode
  restricted?: boolean
}

// DetailList shows a person's profile details, as short lines under the summary.
// own is for the owner's details: their links are marked as theirs, for other
// sites to check, as on the page the server renders.
export function DetailList({ details, domain, own }: { details: PersonDetail[]; domain: string; own?: boolean }) {
  const [all, setAll] = useState(false)
  const lines: Line[] = []
  const languages = details.filter((d) => d.field === 'language')
  details.forEach((d, i) => {
    const key = `${i}`
    const base = { key, icon: icons[d.field] ?? Info, restricted: d.restricted }
    switch (d.field) {
      case 'alt-name':
        return lines.push({ ...base, text: `Also known as ${d.value}` })
      case 'gender':
        return lines.push({ ...base, text: genderText(d.value) })
      case 'birthday':
        return lines.push({ ...base, text: birthdayText(d.value) })
      case 'location':
        return lines.push({ ...base, text: `Lives in ${d.value}` })
      case 'hometown':
        return lines.push({ ...base, text: `From ${d.value}` })
      case 'timezone': {
        const time = localTime(d.value)
        return lines.push({ ...base, text: <span title={d.value}>{time ? `${time} local time` : d.value}</span> })
      }
      case 'job-title':
        return lines.push({ ...base, text: d.value })
      case 'company':
        return lines.push({ ...base, text: `Works at ${d.value}` })
      case 'school':
        return lines.push({ ...base, text: `Studied at ${d.value}` })
      case 'major':
        return lines.push({ ...base, text: `Studied ${d.value}` })
      case 'language':
        // All languages on one line, where the first one is.
        if (d !== languages[0]) return
        return lines.push({
          ...base,
          restricted: languages.some((l) => l.restricted),
          text: `Speaks ${listText(languages.map((l) => languageName(l.value)))}`,
        })
      case 'link': {
        const mail = d.value.startsWith('mailto:')
        const { site, text } = linkParts(d.value)
        return lines.push({
          ...base,
          icon: mail ? Mail : Link2,
          brand: site?.icon,
          verified: d.verified,
          text: (
            <span className="inline-flex items-center gap-1">
              <a
                href={d.value}
                target="_blank"
                rel={own ? 'me noopener noreferrer' : 'noopener noreferrer'}
                className="text-accent hover:underline"
                title={site ? `${site.name}: ${d.value}` : d.value}
              >
                {site && !site.icon ? `${site.name} · ${text}` : text}
              </a>
            </span>
          ),
        })
      }
      default:
        return lines.push({ ...base, text: `${d.label || d.field}: ${d.value}` })
    }
  })
  if (lines.length === 0) return null
  // The first ones, in the owner's order, until asked for the rest.
  const shown = all ? lines : lines.slice(0, shownAtFirst)
  return (
    <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1.5 text-sm text-soft">
      {shown.map(({ key, icon: Icon, brand, verified, text, restricted }) => (
        <li key={key} className="inline-flex min-w-0 items-center gap-1.5">
          <span className={cx('relative inline-flex shrink-0', verified && 'mr-1')}>
            {brand ? (
              <svg viewBox="0 0 24 24" className="size-3.5 fill-current text-soft" role="img" aria-label={brand.title}>
                <path d={brand.path} />
              </svg>
            ) : (
              <Icon className="size-3.5 text-muted" aria-hidden />
            )}
            {verified && (
              <span
                title={`This page links back to ${domain}, so it is theirs`}
                className="absolute -right-1.5 -bottom-1.5 inline-flex size-3 items-center justify-center rounded-full bg-accent ring-2 ring-surface"
              >
                <Check className="size-2 text-on-accent" strokeWidth={4} aria-label="Verified" />
              </span>
            )}
          </span>
          <span className="min-w-0 break-words">{text}</span>
          {restricted && (
            <span title="Not everyone can see this" className="inline-flex">
              <Lock className="size-3 text-muted" aria-label="Not public" />
            </span>
          )}
        </li>
      ))}
      {shown.length < lines.length && (
        <li>
          <button type="button" onClick={() => setAll(true)} className="font-medium text-accent hover:underline">
            More
          </button>
        </li>
      )}
    </ul>
  )
}

const shownAtFirst = 10

function listText(items: string[]): string {
  if (items.length <= 1) return items.join('')
  return items.slice(0, -1).join(', ') + ' and ' + items[items.length - 1]
}
