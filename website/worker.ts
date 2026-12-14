// Serves the built site, and the current names, avatars and follower counts
// for the community page. wrangler.toml says which addresses come here.
import { loadPeople } from './src/lib/people'

interface Env {
  ASSETS: { fetch(request: Request): Promise<Response> }
}

interface Context {
  waitUntil(promise: Promise<unknown>): void
}

async function people(url: string, ctx: Context): Promise<Response> {
  // Cached as a whole, so that visitors cause each instance at most one
  // request every ten minutes per Cloudflare location. The key leaves out the
  // query, which could otherwise be used to get around the cache.
  const cache = (caches as unknown as { default: Cache }).default
  const key = new URL('/community.json', url).href
  const cached = await cache.match(key)
  if (cached) return cached

  const response = Response.json(await loadPeople(), { headers: { 'Cache-Control': 'public, max-age=600' } })
  ctx.waitUntil(cache.put(key, response.clone()))
  return response
}

export default {
  async fetch(request: Request, env: Env, ctx: Context): Promise<Response> {
    const url = new URL(request.url)
    if (url.pathname === '/community.json') return people(request.url, ctx)
    // The front page when its address has a query, see wrangler.toml.
    if (url.pathname === '/site/home') url.pathname = '/'
    return env.ASSETS.fetch(new Request(url, request))
  },
}
