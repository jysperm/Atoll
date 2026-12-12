import type { Media, Person, Post } from './types'

const day = 86_400_000

// timeAgo is the short form shown beside a post: "now", "5m", "3h", "Dec 3".
export function timeAgo(iso: string, now = Date.now()): string {
  const then = new Date(iso).getTime()
  if (Number.isNaN(then)) return ''
  const diff = now - then
  if (diff < 45_000) return 'now'
  if (diff < 3_600_000) return `${Math.max(1, Math.round(diff / 60_000))}m`
  if (diff < day) return `${Math.round(diff / 3_600_000)}h`
  if (diff < 7 * day) return `${Math.round(diff / day)}d`
  const date = new Date(then)
  const sameYear = date.getFullYear() === new Date(now).getFullYear()
  return date.toLocaleDateString('en', { month: 'short', day: 'numeric', year: sameYear ? undefined : 'numeric' })
}

export function fullTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleString('en', { dateStyle: 'medium', timeStyle: 'short' })
}

export function displayName(person: Person): string {
  return person.name?.trim() || person.domain
}

export function initials(person: Person): string {
  const name = displayName(person)
  return (name.match(/\p{L}|\p{N}/u)?.[0] ?? '?').toUpperCase()
}

// A stable colour per domain, for people without an avatar.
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

// Where the interface shows a post: the owner's own items at their public
// address, everyone else's through the thread view.
export function postPath(post: Pick<Post, 'id'>, baseURL: string): string {
  return itemPath(post.id, baseURL)
}

export function itemPath(id: string, baseURL: string): string {
  const prefix = baseURL + '/p/'
  if (id.startsWith(prefix)) return '/p/' + id.slice(prefix.length)
  return '/thread?id=' + encodeURIComponent(id)
}

export function groupPath(url: string, baseURL: string): string {
  const prefix = baseURL + '/g/'
  if (url.startsWith(prefix)) return '/g/' + url.slice(prefix.length)
  return '/group?url=' + encodeURIComponent(url)
}

export function personPath(domain: string): string {
  return '/person?domain=' + encodeURIComponent(domain)
}

// Media of other people's restricted items is only served to a signed
// request, which the instance makes on the owner's behalf.
export function mediaSrc(post: Pick<Post, 'mine' | 'visibility'>, media: Media, owner: boolean): string {
  if (owner && !post.mine && post.visibility === 'restricted') {
    return '/api/proxy?url=' + encodeURIComponent(media.url)
  }
  return media.url
}

// A post's text without markup, for previews and one-line summaries.
export function plainText(post: Pick<Post, 'content' | 'html'>): string {
  if (!post.html) return post.content
  const doc = new DOMParser().parseFromString(post.html, 'text/html')
  return (doc.body.textContent ?? '').replace(/\s+/g, ' ').trim()
}

export function plural(n: number, one: string, many = one + 's'): string {
  return `${n} ${n === 1 ? one : many}`
}

export function cx(...parts: (string | false | null | undefined)[]): string {
  return parts.filter(Boolean).join(' ')
}
