import type { QueryClient } from '@tanstack/react-query'
import type { Post } from './types'

function walk(value: unknown, url: string, change: (post: Post) => Post): unknown {
  if (Array.isArray(value)) {
    const next = value.map((v) => walk(v, url, change))
    return next.some((v, i) => v !== value[i]) ? next : value
  }
  if (!value || typeof value !== 'object') return value
  let result = value as Record<string, unknown>
  for (const key of Object.keys(result)) {
    const before = (value as Record<string, unknown>)[key]
    const after = walk(before, url, change)
    if (after !== before) result = { ...result, [key]: after }
  }
  return result.url === url && result.author ? change(result as unknown as Post) : result
}

// patchPost changes a post wherever it is on screen, without reloading lists
// the reader is in the middle of.
export function patchPost(client: QueryClient, url: string, change: (post: Post) => Post) {
  client.setQueriesData({}, (data: unknown) => walk(data, url, change))
}
