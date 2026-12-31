import { useQuery } from '@tanstack/react-query'
import { call } from './api'
import type { AgentDraft, Chat, Post } from './types'
import { useViewer } from './viewer'

export const useChat = (url: string, enabled = true) =>
  useQuery({ queryKey: ['chat', url], queryFn: () => call<Chat>('conversation_get', { url }), enabled, retry: false, refetchInterval: 20_000 })

// What the owner's agents wrote that waits for them.
export function useDrafts() {
  const viewer = useViewer()
  return useQuery({
    queryKey: ['drafts'],
    queryFn: () => call<{ drafts: AgentDraft[] }>('agent_draft_list').then((r) => r.drafts),
    enabled: viewer.owner,
    refetchInterval: 60_000,
  })
}

export const parentOf = (post: Post) => post.refs?.find((r) => r.rel === 'reply')?.url

// What the owner last said about agents in this post or above it.
export function standing(posts: Post[], from: Post | undefined): Post['agents'] {
  const byURL = new Map(posts.map((post) => [post.url, post]))
  for (let p = from; p; p = byURL.get(parentOf(p) ?? '')) {
    byURL.delete(p.url)
    if (p.mine && p.agents) return p.agents
  }
}
