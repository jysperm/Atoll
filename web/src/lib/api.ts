import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { Media, Session } from './types'

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function parse<T>(res: Response): Promise<T> {
  const text = await res.text()
  let body: unknown = undefined
  try {
    body = text ? JSON.parse(text) : undefined
  } catch {
    // Not JSON: a proxy's error page, most likely.
  }
  if (!res.ok) {
    const message =
      (body as { error?: string } | undefined)?.error ??
      (res.status === 429 ? 'Too many requests. Wait a moment and try again.' : `The instance answered ${res.status}.`)
    throw new ApiError(res.status, message)
  }
  return body as T
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'Could not reach the instance. Check your connection.')
  }
  return parse<T>(res)
}

// call runs one of the instance's operations: the same ones agents use over MCP.
export function call<T>(op: string, input: object = {}): Promise<T> {
  return request<T>('POST', `/api/${op}`, input)
}

export async function upload(file: File, alt = ''): Promise<Media> {
  const form = new FormData()
  form.append('file', file)
  if (alt) form.append('alt', alt)
  let res: Response
  try {
    res = await fetch('/api/upload', { method: 'POST', credentials: 'same-origin', body: form })
  } catch {
    throw new ApiError(0, 'The upload did not go through. Check your connection.')
  }
  return parse<Media>(res)
}

export function useSession() {
  return useQuery({
    queryKey: ['session'],
    queryFn: () => request<Session>('GET', '/api/session'),
    staleTime: 30_000,
    refetchInterval: 60_000,
  })
}

// useRefresh returns a function that reloads everything showing content,
// for after an action that may have changed any of it.
export function useRefresh() {
  const client = useQueryClient()
  return (...keys: string[]) => {
    const all = keys.length ? keys : ['timeline', 'thread', 'posts', 'public', 'person', 'group', 'notifications', 'reactors', 'topics', 'insights']
    return Promise.all(all.map((key) => client.invalidateQueries({ queryKey: [key] })))
  }
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message
  return 'Something went wrong.'
}
