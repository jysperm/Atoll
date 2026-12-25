import { language, t } from './i18n'
import type { Person, Post } from './types'

const day = 86_400_000

// What dates follow. Thai would count years from the Buddhist era, but the year
// of a birthday is entered in the common one.
export const dateTag = () => (language === 'th' ? 'th-u-ca-gregory' : language)

type Ago = { unit: 'now' } | { unit: 'minutes' | 'hours' | 'days'; n: number } | { unit: 'date'; date: string }

function ago(iso: string, now: number): Ago | undefined {
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return undefined
  const diff = now - then
  if (diff < 45_000) return { unit: 'now' }
  if (diff < 3_600_000) return { unit: 'minutes', n: Math.max(1, Math.round(diff / 60_000)) }
  if (diff < day) return { unit: 'hours', n: Math.round(diff / 3_600_000) }
  if (diff < 7 * day) return { unit: 'days', n: Math.round(diff / day) }
  const date = new Date(then)
  const sameYear = date.getFullYear() === new Date(now).getFullYear()
  return { unit: 'date', date: date.toLocaleDateString(dateTag(), { month: 'short', day: 'numeric', year: sameYear ? undefined : 'numeric' }) }
}

// timeAgo is the short form shown beside a post: "now", "5m", "3h", "Dec 3".
export function timeAgo(iso: string, now = Date.now()): string {
  const at = ago(iso, now)
  if (!at) return ''
  return at.unit === 'now' ? t.time.now : at.unit === 'date' ? at.date : t.time[at.unit](at.n)
}

// timeSince is the same as part of a sentence: "just now", "5m ago", "on Dec 3".
export function timeSince(iso: string, now = Date.now()): string {
  const at = ago(iso, now)
  if (!at) return ''
  if (at.unit === 'now') return t.time.justNow
  if (at.unit === 'date') return t.time.onDate(at.date)
  return { minutes: t.time.minutesAgo, hours: t.time.hoursAgo, days: t.time.daysAgo }[at.unit](at.n)
}

export function fullTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString(dateTag(), { dateStyle: 'medium', timeStyle: 'short' })
}

export function displayName(person: Person): string {
  return person.name?.trim() || person.domain
}

// names joins people as "Hana, Mara and 6 others".
export function names(people: Person[], shown = 2): string {
  const list = people.map(displayName)
  return list.length > shown + 1 ? t.common.andOthers(list.slice(0, shown), list.length - shown) : t.common.list(list)
}

// Two hues and a lightness that stay the same for a domain. Lightness varies
// as well because hue alone makes too many people look alike.
function palette(domain: string): { from: number; to: number; light: number } {
  let h = 2166136261
  for (let i = 0; i < domain.length; i++) h = Math.imul(h ^ domain.charCodeAt(i), 16777619)
  h ^= h >>> 15
  h = Math.imul(h, 2246822507)
  h = (h ^ (h >>> 13)) >>> 0
  const from = h % 360
  const turn = 30 + ((h >>> 9) % 81)
  return { from, to: (from + ((h >>> 17) & 1 ? turn : 360 - turn)) % 360, light: 34 + 6 * ((h >>> 19) % 4) }
}

// The avatar of someone who has not set one.
export function defaultAvatar(domain: string): string {
  const { from, to, light } = palette(domain)
  return `radial-gradient(ellipse 16% 16% at 68% 30%, rgb(255 255 255 / 0.35) 96%, transparent), linear-gradient(135deg, hsl(${from} 52% ${light}%), hsl(${to} 62% ${light + 24}%))`
}

export function banner(domain: string): string {
  const { from, to } = palette(domain)
  return `linear-gradient(120deg, hsl(${from} 52% var(--banner-from)), hsl(${to} 62% var(--banner-to)))`
}

// A stable colour for groups without an icon.
export function tint(seed: string): string {
  let hash = 0
  for (let i = 0; i < seed.length; i++) hash = (hash * 31 + seed.charCodeAt(i)) | 0
  return `hsl(${Math.abs(hash) % 360} 42% 46%)`
}

export function hostOf(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return ''
  }
}

// groupName is what to call a group whose name is not known here: its address
// without the scheme, as its owner's domain alone does not tell groups apart.
export function groupName(group: { url: string; name?: string }): string {
  if (group.name) return group.name
  try {
    const u = new URL(group.url)
    return u.host + u.pathname
  } catch {
    return group.url
  }
}

export function shortURL(url: string): string {
  try {
    const u = new URL(url)
    const path = u.pathname === '/' ? '' : u.pathname
    const full = u.host + path
    return full.length > 48 ? full.slice(0, 47) + '…' : full
  } catch {
    return url
  }
}

// Where the interface shows posts and groups: the owner's own at their public
// address, everyone else's under that person. What is not the address of one
// is returned as it is.
function localPath(url: string, kind: 'posts' | 'groups', baseURL: string): string {
  const [, origin, domain, id] = url.match(new RegExp(`^(https?://([^/]+))/${kind}/([^/?#]+)/?$`)) ?? []
  if (!id) return url
  return (origin === baseURL ? '' : personPath(domain)) + `/${kind}/${id}`
}

export function itemPath(url: string, baseURL: string): string {
  return localPath(url, 'posts', baseURL)
}

// groupPath leads to what is posted in a group, or to its details: who is in
// it, its settings, and joining or leaving it.
export function groupPath(url: string, baseURL: string, about = false): string {
  return localPath(url, 'groups', baseURL) + (about ? '/about' : '')
}

// urlAt is the opposite of the two: what a page with these parameters is about.
export function urlAt(baseURL: string, kind: 'posts' | 'groups', id: string, domain?: string): string {
  return (domain ? baseURL.replace(/\/\/.*/, '//' + domain) : baseURL) + `/${kind}/${id}`
}

export function inGroups(pathname: string): boolean {
  return /^(\/people\/[^/]+)?\/groups(\/|$)/.test(pathname) || pathname === '/manage-groups'
}

export function personPath(domain: string): string {
  return '/people/' + domain
}

export function profileURL(person: Pick<Person, 'domain' | 'profile'>): string {
  return person.profile || `${location.protocol}//${person.domain}/`
}

// A post's text without markup, for previews and one-line summaries.
export function plainText(post: Pick<Post, 'content' | 'html'>): string {
  if (!post.html) return post.content
  const doc = new DOMParser().parseFromString(post.html, 'text/html')
  return (doc.body.textContent ?? '').replace(/\s+/g, ' ').trim()
}

// What stands for a post in a line or two: its title, its text or, without
// either, what it carries, such as "[Image]".
export function previewText(post: Pick<Post, 'title' | 'content' | 'html' | 'media'>): string {
  const text = post.title || plainText(post)
  const mime = post.media?.[0]?.mime
  if (text || !mime) return text
  return `[${mime.startsWith('image/') ? t.post.image : mime.startsWith('video/') ? t.post.video : t.post.audio}]`
}

// Days such as "2026-12-14", which the server counts in its own time zone.
export function shiftDay(day: string, n: number): string {
  const date = new Date(day + 'T00:00:00Z')
  date.setUTCDate(date.getUTCDate() + n)
  return date.toISOString().slice(0, 10)
}

export function formatDay(day: string, year = false): string {
  return new Date(day + 'T00:00:00Z').toLocaleDateString(dateTag(), { month: 'short', day: 'numeric', year: year ? 'numeric' : undefined, timeZone: 'UTC' })
}

export function count(n: number): string {
  return n < 10_000 ? n.toLocaleString(language) : n.toLocaleString(language, { notation: 'compact', maximumFractionDigits: 1 })
}

// A birthday in words, with the month in full.
export function longDay(month: number, day: number, year?: number): string {
  const date = new Date(Date.UTC(2000, month - 1, day))
  if (year) date.setUTCFullYear(year)
  return date.toLocaleDateString(language === 'en' ? 'en-GB' : dateTag(), { month: 'long', day: 'numeric', year: year ? 'numeric' : undefined, timeZone: 'UTC' })
}

// For a narrow menu. Thai names are long, and mostly written short.
export function monthNames(): string[] {
  const month = language === 'th' ? 'short' : 'long'
  return Array.from({ length: 12 }, (_, i) => new Date(Date.UTC(2000, i)).toLocaleDateString(dateTag(), { month, timeZone: 'UTC' }))
}

export function cx(...parts: (string | false | null | undefined)[]): string {
  return parts.filter(Boolean).join(' ')
}
