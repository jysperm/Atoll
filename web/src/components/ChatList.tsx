import { useCallback } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { MessagesSquare } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { cx, names, previewText, timeAgo } from '../lib/format'
import { t } from '../lib/i18n'
import { PostLink, useSidePost } from '../lib/side'
import type { ChatList as List } from '../lib/types'
import { LoadMore } from './Layout'
import { Avatar, Badge, Empty, ErrorNote, Loading } from './ui'

export function ChatList() {
  const { url: openURL } = useSidePost()
  const list = useInfiniteQuery({
    queryKey: ['chats'],
    queryFn: ({ pageParam }) => call<List>('conversation_list', { before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    refetchInterval: 60_000,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = list
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])
  if (list.isLoading) return <Loading />
  if (!list.data) return <ErrorNote className="m-4">{errorMessage(list.error)}</ErrorNote>
  const chats = list.data.pages.flatMap((page) => page.conversations)
  if (chats.length === 0) {
    return (
      <Empty title={t.chat.empty} icon={<MessagesSquare className="size-5" />}>
        {t.chat.emptyText}
      </Empty>
    )
  }
  return (
    <>
      {chats.map((c) => (
        <PostLink key={c.url} url={c.url} className={cx('flex gap-3 border-b border-line px-4 py-3 transition-colors hover:bg-sunken/60', openURL === c.url && 'bg-sunken')}>
          <span className="relative size-10 shrink-0">
            {c.with.length > 1 ? (
              <>
                <Avatar person={c.with[0]} size={28} />
                <span className="absolute right-0 bottom-0 rounded-full ring-2 ring-surface">
                  <Avatar person={c.with[1]} size={24} />
                </span>
              </>
            ) : (
              <Avatar person={c.with[0] ?? c.last.author} size={40} />
            )}
          </span>
          <span className="min-w-0 flex-1">
            <span className="flex items-center gap-1.5 leading-[22px]">
              <span className={cx('min-w-0 truncate', c.unread ? 'font-semibold' : 'font-medium')}>{names(c.with.length ? c.with : [c.last.author])}</span>
              <span className="shrink-0 text-[14px] text-muted">· {timeAgo(c.last.published_at)}</span>
              {c.unread && <span className="ml-auto size-2 shrink-0 rounded-full bg-accent" />}
            </span>
            <span className={cx('line-clamp-2 text-sm', c.unread ? 'text-ink' : 'text-muted')}>{c.last.mine ? t.chat.you(previewText(c.last)) : previewText(c.last)}</span>
            {c.draft && (
              <span className="mt-1 block">
                <Badge tone="accent">{t.ask.waiting}</Badge>
              </span>
            )}
          </span>
        </PostLink>
      ))}
      <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
    </>
  )
}
