// Cloudflare Pages serves this at /api/people. The people page asks it for
// current names, avatars and follower counts.
import { loadPeople } from '../../src/lib/people'

interface Context {
  request: Request
  waitUntil(promise: Promise<unknown>): void
}

export async function onRequestGet({ request, waitUntil }: Context): Promise<Response> {
  // Cached as a whole, so that visitors cause each instance at most one
  // request every ten minutes per Cloudflare location. The key leaves out the
  // query, which could otherwise be used to get around the cache.
  const cache = (caches as unknown as { default: Cache }).default
  const key = new URL('/api/people', request.url).href
  const cached = await cache.match(key)
  if (cached) return cached

  const response = Response.json(await loadPeople(), { headers: { 'Cache-Control': 'public, max-age=600' } })
  waitUntil(cache.put(key, response.clone()))
  return response
}
