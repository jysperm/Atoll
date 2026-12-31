import { language, t } from './i18n'
import type { Annotation, Person, Post, PostLocation, Quote, Translation } from './types'
import { warningText } from './warnings'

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

// The avatar of someone who has not set one. internal/app/icons.go draws the same.
export function defaultAvatar(domain: string): string {
  const { from, to, light } = palette(domain)
  return `radial-gradient(ellipse 16% 16% at 68% 30%, rgb(255 255 255 / 0.35) 96%, transparent), linear-gradient(135deg, hsl(${from} 52% ${light}%), hsl(${to} 62% ${light + 24}%))`
}

export function banner(domain: string): string {
  const { from, to } = palette(domain)
  return `linear-gradient(120deg, hsl(${from} 52% var(--banner-from)), hsl(${to} 62% var(--banner-to)))`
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

type Kind = 'posts' | 'groups' | 'collections'

// Where the interface shows posts, groups and collections: the owner's own at their public
// address, everyone else's under that person. What is not the address of one
// is returned as it is.
function localPath(url: string, kind: Kind, baseURL: string): string {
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

export function collectionPath(url: string, baseURL: string): string {
  return localPath(url, 'collections', baseURL)
}

// urlAt is the opposite of these: what a page with these parameters is about.
export function urlAt(baseURL: string, kind: Kind, id: string, domain?: string): string {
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

// What the owner is shown of a post: the translation by their agent, if there is one.
export function translated<T extends { title?: string; content: string; html?: string; annotation?: Annotation; translation?: Translation }>(post: T): T {
  const text = post.translation ?? post.annotation?.translation
  if (!text) return post
  // An agent can translate the title only, such as when the rest is a link.
  return { ...post, title: text.title || post.title, ...(text.content && { content: text.content, html: text.html }) }
}

// A post's text without markup, for previews and one-line summaries.
export function plainText(post: Pick<Post, 'content' | 'html'>): string {
  if (!post.html) return post.content
  const doc = new DOMParser().parseFromString(post.html, 'text/html')
  return (doc.body.textContent ?? '').replace(/\s+/g, ' ').trim()
}

export const warningLabel = (warning: string) => warningText(warning, t.notifications.sentences.warnings)

// Where nothing else tells it from the author's words.
export const warningNote = (warning: string) => `[${warningLabel(warning)}]`

// What stands for a post in a line or two: its title, its text or, without
// either, what it carries, such as "[Image]". A warning takes the place of all
// but the title.
export function previewText(original: Pick<Post, 'title' | 'content' | 'html' | 'media' | 'warning' | 'annotation'> & { translation?: Translation }): string {
  const post = translated(original)
  const text = post.title || (post.warning ? warningNote(post.warning) : plainText(post))
  const mime = post.media?.[0]?.mime
  if (text || !mime) return text
  return `[${mime.startsWith('image/') ? t.post.image : mime.startsWith('video/') ? t.post.video : t.post.audio}]`
}

// Text with its links, whose atoll is as in data-atoll.
export interface TextPart {
  text: string
  href?: string
  atoll?: string
}

// The same as plainText, but for the links in it.
function textParts(html: string): TextPart[] {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  const parts: TextPart[] = []
  let space = true
  const walk = (node: Node, link?: HTMLAnchorElement) => {
    if (node.nodeType === Node.TEXT_NODE) {
      let text = (node.textContent ?? '').replace(/\s+/g, ' ')
      if (space) text = text.trimStart()
      if (!text) return
      space = text.endsWith(' ')
      parts.push({ text, href: link?.href, atoll: link?.dataset.atoll })
    } else {
      node.childNodes.forEach((child) => walk(child, node instanceof HTMLAnchorElement ? node : link))
    }
  }
  walk(doc.body)
  return parts
}

function splitParts(parts: TextPart[], length: number): [TextPart[], TextPart[]] {
  const head: TextPart[] = []
  const rest: TextPart[] = []
  for (const part of parts) {
    const text = part.text.slice(length)
    if (length > 0) head.push({ ...part, text: part.text.slice(0, length) })
    if (text) rest.push({ ...part, text: rest.length ? text : text.trimStart() })
    length = Math.max(0, length - part.text.length)
  }
  return [head, rest.filter((part) => part.text)]
}

// What stands for a post in a list of titles. One without a title begins with
// its first line or sentence, if that is short enough to be one and more than
// a link. borrowed tells that a post without words of its own has those of
// what it quotes.
export function headline(post: Post): { title: TextPart[]; text: TextPart[]; borrowed?: boolean } {
  if (post.warning) return { title: post.title ? [{ text: post.title }] : [], text: [{ text: warningNote(post.warning) }] }
  const text = plainText(post)
  const parts = post.html ? textParts(post.html) : text ? [{ text }] : []
  if (post.title) return { title: [{ text: post.title }], text: parts }
  if (!text) {
    const quote = post.quotes?.[0]
    if (quote?.preview) {
      return { title: [{ text: quote.preview.title }], text: quote.preview.description ? [{ text: quote.preview.description }] : [], borrowed: true }
    }
    if (quote?.post && !quote.post.deleted) return { title: [], text: [{ text: previewText(quote.post) }], borrowed: true }
    return { title: [], text: [{ text: previewText(post) }] }
  }
  const doc = new DOMParser().parseFromString(post.html ?? '', 'text/html')
  const line = (doc.body.firstElementChild?.textContent ?? '').trim().split('\n')[0].replace(/\s+/g, ' ')
  const short = (s: string | undefined) => (s && s.length <= 80 && !/^https?:\S+$/.test(s) ? s : '')
  const title = short(line) || short(text.match(/^.+?(?:[。！？]|[.!?](?=\s|$))/u)?.[0])
  if (!title || !text.startsWith(title)) return { title: [], text: parts }
  const [head, rest] = splitParts(parts, title.length)
  return { title: head, text: rest }
}

// The same in one line.
export function headlineText(post: Post): string {
  const { title, text } = headline(post)
  return (title.length ? title : text).map((part) => part.text).join('')
}

// The picture that stands for a post: its own, or that of what it quotes.
export function pictureOf(post: Post): string | undefined {
  return post.warning ? undefined : (ownPicture(post) ?? post.quotes?.map(quotePicture).find(Boolean))
}

export function ownPicture(post: Pick<Post, 'media' | 'warning'>): string | undefined {
  if (post.warning) return undefined
  const image = post.media?.find((m) => m.mime.startsWith('image/'))
  return image && (image.thumbnail ?? image.url)
}

export function quotePicture(quote: Quote): string | undefined {
  return (quote.post && ownPicture(quote.post)) ?? quote.preview?.image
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

export const placeName = ({ label, latitude, longitude }: PostLocation) => label || `${latitude}, ${longitude}`
