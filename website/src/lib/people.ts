// Shared by the page, which loads everyone once when the site is built, and by
// functions/api/people.ts, which keeps the page up to date afterwards.
import domains from '../people.json'

export interface Person {
  domain: string
  name?: string
  summary?: string
  avatar?: string
  followers?: number
}

const text = (value: unknown) => (typeof value === 'string' && value.trim() ? value.trim() : undefined)

async function load(domain: string): Promise<Person> {
  // Part of Atoll's client API rather than of the protocol, whose instance
  // document does not say how many people follow someone.
  const res = await fetch(`https://${domain}/api/public_profile`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{}',
    signal: AbortSignal.timeout(8000),
  })
  if (!res.ok) throw new Error(`${domain} answered ${res.status}`)
  const { profile, followers } = (await res.json()) as { profile?: Record<string, unknown>; followers?: unknown }
  const avatar = text(profile?.avatar)
  return {
    domain,
    name: text(profile?.name),
    summary: text(profile?.summary),
    avatar: avatar?.startsWith('https://') ? avatar : undefined,
    followers: typeof followers === 'number' ? followers : undefined,
  }
}

// Someone whose instance does not answer is reported with nothing but the domain.
export function loadPeople(): Promise<Person[]> {
  return Promise.all(
    domains.map((domain) =>
      load(domain).catch((err) => {
        console.warn(`people: ${err}`)
        return { domain }
      }),
    ),
  )
}

export function followerText(followers: number | undefined): string {
  return followers === undefined ? '' : `${followers.toLocaleString('en')} ${followers === 1 ? 'follower' : 'followers'}`
}
