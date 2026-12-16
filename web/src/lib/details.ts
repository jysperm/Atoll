import {
  siBehance,
  siBilibili,
  siBluesky,
  siCodeberg,
  siDouban,
  siDribbble,
  siFacebook,
  siFlickr,
  siGithub,
  siGitlab,
  siInstagram,
  siMastodon,
  siMedium,
  siReddit,
  siSinaweibo,
  siSoundcloud,
  siSpotify,
  siSteam,
  siStackoverflow,
  siSubstack,
  siTelegram,
  siThreads,
  siTiktok,
  siTwitch,
  siUnsplash,
  siX,
  siXiaohongshu,
  siYoutube,
  siZhihu,
  type SimpleIcon,
} from 'simple-icons'
import { shortURL } from './format'

// The fields the protocol defines, in the order the editor offers them.
export const definedFields: { field: string; name: string; placeholder?: string }[] = [
  { field: 'location', name: 'Location', placeholder: 'Lisbon, Portugal' },
  { field: 'hometown', name: 'Hometown', placeholder: 'Bristol, United Kingdom' },
  { field: 'job-title', name: 'Job title', placeholder: 'Compiler engineer' },
  { field: 'company', name: 'Company', placeholder: 'Acme' },
  { field: 'school', name: 'School', placeholder: 'University of Bristol' },
  { field: 'major', name: 'Major', placeholder: 'Computer Science' },
  { field: 'link', name: 'Link', placeholder: 'https://github.com/you' },
  { field: 'language', name: 'Language' },
  { field: 'timezone', name: 'Time zone' },
  { field: 'birthday', name: 'Birthday' },
  { field: 'gender', name: 'Gender' },
  { field: 'alt-name', name: 'Other name', placeholder: 'A nickname, or your name in another script' },
]

export function fieldName(field: string, label?: string): string {
  return definedFields.find((f) => f.field === field)?.name ?? label ?? field
}

// Sites whose links are shown with their icon (Simple Icons, CC0) and the
// handle. LinkedIn asked Simple Icons to remove theirs.
const sites: Record<string, Site> = {
  'github.com': { name: 'GitHub', icon: siGithub },
  'gitlab.com': { name: 'GitLab', icon: siGitlab },
  'codeberg.org': { name: 'Codeberg', icon: siCodeberg },
  'stackoverflow.com': { name: 'Stack Overflow', icon: siStackoverflow, before: ['users'] },
  'x.com': { name: 'X', icon: siX },
  'twitter.com': { name: 'X', icon: siX },
  'bsky.app': { name: 'Bluesky', icon: siBluesky, before: ['profile'] },
  'threads.net': { name: 'Threads', icon: siThreads },
  'threads.com': { name: 'Threads', icon: siThreads },
  'instagram.com': { name: 'Instagram', icon: siInstagram },
  'facebook.com': { name: 'Facebook', icon: siFacebook },
  'linkedin.com': { name: 'LinkedIn', before: ['in'] },
  'youtube.com': { name: 'YouTube', icon: siYoutube, before: ['channel', 'c', 'user'] },
  'tiktok.com': { name: 'TikTok', icon: siTiktok },
  'twitch.tv': { name: 'Twitch', icon: siTwitch },
  'reddit.com': { name: 'Reddit', icon: siReddit, before: ['user', 'u'] },
  'medium.com': { name: 'Medium', icon: siMedium },
  'mastodon.social': { name: 'Mastodon', icon: siMastodon },
  'dribbble.com': { name: 'Dribbble', icon: siDribbble },
  'behance.net': { name: 'Behance', icon: siBehance },
  'flickr.com': { name: 'Flickr', icon: siFlickr, before: ['photos', 'people'] },
  'unsplash.com': { name: 'Unsplash', icon: siUnsplash },
  'soundcloud.com': { name: 'SoundCloud', icon: siSoundcloud },
  'open.spotify.com': { name: 'Spotify', icon: siSpotify, before: ['user', 'artist'] },
  't.me': { name: 'Telegram', icon: siTelegram },
  'telegram.me': { name: 'Telegram', icon: siTelegram },
  'steamcommunity.com': { name: 'Steam', icon: siSteam, before: ['id', 'profiles'] },
  'weibo.com': { name: 'Weibo', icon: siSinaweibo, before: ['u'] },
  'zhihu.com': { name: 'Zhihu', icon: siZhihu, before: ['people'] },
  'bilibili.com': { name: 'Bilibili', icon: siBilibili },
  'space.bilibili.com': { name: 'Bilibili', icon: siBilibili },
  'douban.com': { name: 'Douban', icon: siDouban, before: ['people'] },
  'xiaohongshu.com': { name: 'Xiaohongshu', icon: siXiaohongshu, before: ['user', 'profile'] },
}
const substack: Site = { name: 'Substack', icon: siSubstack }

export interface Site {
  name: string
  icon?: SimpleIcon
  // Path segments that come before the handle there, as in
  // bsky.app/profile/alice.bsky.social.
  before?: string[]
}

// linkParts says how to show a link: the site it is on, if known, and the
// text, which is the handle there when there is one.
export function linkParts(value: string): { site?: Site; text: string } {
  if (value.startsWith('mailto:')) return { text: decodeURIComponent(value.slice(7).split('?')[0]) }
  try {
    const u = new URL(value)
    const host = u.hostname.replace(/^(www|m)\./, '')
    // On Substack the handle is the subdomain.
    if (host.endsWith('.substack.com')) return { site: substack, text: host.slice(0, -'.substack.com'.length) }
    const site = sites[host]
    if (!site) return { text: shortURL(value) }
    const handle = u.pathname
      .split('/')
      .filter(Boolean)
      .find((part) => !site.before?.includes(part))
    return { site, text: handle ? decodeURIComponent(handle) : site.name }
  } catch {
    return { text: value }
  }
}

const months = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

export function birthdayText(value: string): string {
  if (/^\d{4}$/.test(value)) return `Born in ${value}`
  const m = /^(\d{4}|-)-(\d{2})-(\d{2})$/.exec(value)
  if (!m) return value
  const day = `${Number(m[3])} ${months[Number(m[2]) - 1]}`
  return m[1] === '-' ? `Birthday ${day}` : `Born ${day} ${m[1]}`
}

export function genderText(value: string): string {
  return value === 'male' ? 'Male' : value === 'female' ? 'Female' : value
}

export function languageName(tag: string): string {
  try {
    return new Intl.DisplayNames(['en'], { type: 'language' }).of(tag) ?? tag
  } catch {
    return tag
  }
}

export function localTime(zone: string, now = new Date()): string {
  try {
    return new Intl.DateTimeFormat('en-GB', { timeZone: zone, hour: '2-digit', minute: '2-digit' }).format(now)
  } catch {
    return ''
  }
}

// Languages offered in the editor; any other BCP 47 tag can be typed.
export const commonLanguages = ['en', 'zh', 'es', 'ar', 'hi', 'pt', 'fr', 'de', 'ja', 'ru', 'ko', 'it', 'tr', 'vi', 'id', 'nl', 'pl', 'th', 'uk', 'sv']

export function timeZones(): string[] {
  try {
    return Intl.supportedValuesOf('timeZone')
  } catch {
    return []
  }
}
