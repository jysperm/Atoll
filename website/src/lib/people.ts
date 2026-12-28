// Shared by the page, which loads everyone once when the site is built, and by
// worker.ts, which keeps the page up to date afterwards.
import listed from '../people.json'

type Kind = keyof typeof listed

export interface Person {
  domain: string
  kind: Kind
  home?: string
  name?: string
  summary?: string
  avatar?: string
  followers?: number
  posted?: string
}

const text = (value: unknown) => (typeof value === 'string' && value.trim() ? value.trim() : undefined)

// The root of the domain can be another website than the profile.
async function loadHome(domain: string): Promise<Pick<Person, 'home'>> {
  const res = await fetch(`https://${domain}/feed.json`, { signal: AbortSignal.timeout(8000) })
  if (!res.ok) throw new Error(`${domain} answered ${res.status} for its feed`)
  const feed = (await res.json()) as { home_page_url?: unknown }
  const home = text(feed.home_page_url)
  return { home: home?.startsWith(`https://${domain}/`) ? home : undefined }
}

async function call(domain: string, operation: string, input: object): Promise<unknown> {
  const res = await fetch(`https://${domain}/api/${operation}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
    signal: AbortSignal.timeout(8000),
  })
  if (!res.ok) throw new Error(`${domain} answered ${res.status} for ${operation}`)
  return res.json()
}

// The latest post on the profile, which has no replies or posts in groups.
async function loadPosted(domain: string): Promise<Pick<Person, 'posted'>> {
  const { posts } = (await call(domain, 'public_timeline', { only: 'posts', limit: 1 })) as {
    posts?: { published_at?: unknown }[]
  }
  return { posted: text(posts?.[0]?.published_at) }
}

async function loadProfile(domain: string): Promise<Omit<Person, 'domain' | 'kind'>> {
  // Part of Atoll's client API rather than of the protocol, whose instance
  // document does not say how many people follow someone.
  const { profile, followers } = (await call(domain, 'public_profile', {})) as {
    profile?: Record<string, unknown>
    followers?: unknown
  }
  const avatar = text(profile?.avatar)
  return {
    name: text(profile?.name),
    summary: text(profile?.summary),
    avatar: avatar?.startsWith('https://') ? avatar : undefined,
    followers: typeof followers === 'number' ? followers : undefined,
  }
}

// The project's own account comes first, then whoever posted last.
export function byPosted(a: Pick<Person, 'domain' | 'posted'>, b: Pick<Person, 'domain' | 'posted'>): number {
  const own = Number(b.domain === 'atoll.land') - Number(a.domain === 'atoll.land')
  return own || (Date.parse(b.posted ?? '') || 0) - (Date.parse(a.posted ?? '') || 0)
}

// What an instance does not answer is left out.
export function loadPeople(): Promise<Person[]> {
  const optional = <T>(loading: Promise<T>) =>
    loading.catch((err) => {
      console.warn(`people: ${err}`)
      return undefined
    })
  const all = (Object.keys(listed) as Kind[]).flatMap((kind) => listed[kind].map((domain) => ({ domain, kind })))
  return Promise.all(
    all.map(async ({ domain, kind }) => {
      const [profile, home, posted] = await Promise.all([
        optional(loadProfile(domain)),
        optional(loadHome(domain)),
        optional(loadPosted(domain)),
      ])
      return { domain, kind, ...profile, ...home, ...posted }
    }),
  )
}
