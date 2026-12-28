// Serves the built site in the visitor's language, and the community page with
// current data in it. wrangler.toml says which addresses come here.
import { loadPeople, type Person } from './src/lib/people'

interface Env {
  ASSETS: { fetch(request: Request): Promise<Response> }
}

interface Context {
  waitUntil(promise: Promise<unknown>): void
}

// Loading takes as long as the slowest instance, so visitors get what is in the
// cache, and what is older than ten minutes is replaced for the next one.
async function people(url: URL, ctx: Context): Promise<Person[]> {
  const cache = (caches as unknown as { default: Cache }).default
  const key = new URL('/site/people', url).href
  const load = async () => {
    const people = await loadPeople()
    const headers = { 'Cache-Control': 'public, max-age=86400' }
    await cache.put(key, Response.json({ loaded: Date.now(), people }, { headers }))
    return people
  }
  const cached = await cache.match(key)
  if (cached) {
    const { loaded, people } = (await cached.json()) as { loaded: number; people: Person[] }
    if (Date.now() - loaded > 600_000) ctx.waitUntil(load())
    return people
  }
  const loading = load().catch(() => [])
  ctx.waitUntil(loading)
  return Promise.race([loading, new Promise<Person[]>((resolve) => setTimeout(resolve, 1000, []))])
}

// Puts the people into the page rather than have it ask for them, which would
// move the cards after they are shown.
async function withPeople(response: Response, people: Person[]): Promise<Response> {
  const json = JSON.stringify(people).replaceAll('<', '\\u003c')
  const html = (await response.text()).replace('id="current">[]<', () => `id="current">${json}<`)
  const headers = new Headers(response.headers)
  // It stands for the built page, without the people.
  headers.delete('ETag')
  headers.delete('Content-Length')
  return new Response(html, { status: response.status, headers })
}

// The page in the language chosen in the menu, which src/layouts/Base.astro
// keeps in a cookie, or in English.
async function page(url: URL, request: Request, env: Env): Promise<Response> {
  const get = (path: string) => env.ASSETS.fetch(new Request(new URL(path + url.search, url), request))
  const language = /(?:^|;\s*)site_language=([a-z-]+)/.exec(request.headers.get('Cookie') ?? '')?.[1]
  const own = language && language !== 'en' ? await get(`/${language}${url.pathname === '/' ? '' : url.pathname}`) : undefined
  let response = own
  // Redirects are to addresses without a language, so the English page has
  // them. An address that is wrong in English too gets the page about that in
  // the visitor's language.
  if (!own || (own.status !== 200 && own.status !== 304)) {
    const english = await get(url.pathname)
    response = own && english.status === 404 ? own : english
  }
  response = new Response(response!.body, response)
  response.headers.append('Vary', 'Cookie')
  return response
}

export default {
  async fetch(request: Request, env: Env, ctx: Context): Promise<Response> {
    const url = new URL(request.url)
    // The front page when its address has a query, see wrangler.toml.
    if (url.pathname === '/site/home') url.pathname = '/'
    if (url.pathname === '/community') {
      const [response, current] = await Promise.all([page(url, request, env), people(url, ctx)])
      return response.status === 200 ? withPeople(response, current) : response
    }
    return page(url, request, env)
  },
}
