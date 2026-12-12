import { useCallback, useEffect } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { AtSign, Bell, Heart, Link2, MessageCircle, Quote, Repeat2, UserPlus, UsersRound } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { cx, displayName, groupPath, hostOf, personPath, plainText, postPath, timeAgo } from '../lib/format'
import type { Notification, NotificationList } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { LoadMore } from '../components/Layout'
import { Avatar, Empty, ErrorNote, Loading, PageHeader } from '../components/ui'

interface Shape {
  icon: React.ReactNode
  text: React.ReactNode
  excerpt?: string
  to: string
}

function describe(n: Notification, baseURL: string): Shape {
  const who = <b className="font-semibold">{displayName(n.actor)}</b>
  const group = n.group ? <b className="font-semibold">{n.group.name || hostOf(n.group.url)}</b> : 'a group'
  const postTo = n.post ? postPath(n.post, baseURL) : n.target ? postPath(n.target, baseURL) : '/home'
  const targetTo = n.target ? postPath(n.target, baseURL) : postTo
  const groupTo = n.group ? groupPath(n.group.url, baseURL) : '/groups'
  switch (n.kind) {
    case 'reply':
      return { icon: <MessageCircle className="text-accent" />, text: <>{who} replied to you</>, excerpt: n.post && (n.post.title || plainText(n.post)), to: postTo }
    case 'mention':
      return { icon: <AtSign className="text-accent" />, text: <>{who} mentioned you</>, excerpt: n.post && (n.post.title || plainText(n.post)), to: postTo }
    case 'quote':
      return { icon: <Quote className="text-accent" />, text: <>{who} quoted your post</>, excerpt: n.post && (n.post.title || plainText(n.post)), to: postTo }
    case 'like':
      return { icon: <Heart className="fill-current text-like" />, text: <>{who} liked your post</>, excerpt: n.target && (n.target.title || plainText(n.target)), to: targetTo }
    case 'repost':
      return { icon: <Repeat2 className="text-repost" />, text: <>{who} reposted your post</>, excerpt: n.target && (n.target.title || plainText(n.target)), to: targetTo }
    case 'follow':
      return { icon: <UserPlus className="text-accent" />, text: <>{who} followed you</>, to: personPath(n.actor.domain) }
    case 'invite':
      return { icon: <UsersRound className="text-accent" />, text: <>{who} invited you to {group}</>, to: groupTo }
    case 'join_request':
      return { icon: <UsersRound className="text-accent" />, text: <>{who} asked to join {group}</>, to: groupTo }
    case 'member_joined':
      return { icon: <UsersRound className="text-accent" />, text: <>{who} joined {group}</>, to: groupTo }
    case 'member_left':
      return { icon: <UsersRound className="text-muted" />, text: <>{who} left {group}</>, to: groupTo }
    case 'group_joined':
      return { icon: <UsersRound className="text-accent" />, text: <>You are now a member of {group}</>, to: groupTo }
    case 'outside_mention':
      return {
        icon: <Link2 className="text-accent" />,
        text: (
          <>
            <b className="font-semibold">{n.url ? hostOf(n.url) : 'A page'}</b> linked to your post. It is waiting for your approval.
          </>
        ),
        excerpt: n.target && (n.target.title || plainText(n.target)),
        to: targetTo,
      }
    default:
      return { icon: <Bell className="text-muted" />, text: <>{who}: {n.kind}</>, to: postTo }
  }
}

export function NotificationsPage() {
  const viewer = useViewer()
  const client = useQueryClient()
  const list = useInfiniteQuery({
    queryKey: ['notifications'],
    queryFn: ({ pageParam }) => call<NotificationList>('notifications_list', { before: pageParam || undefined }),
    initialPageParam: 0,
    getNextPageParam: (last) => last.next || undefined,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = list
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])

  // Seeing the list is reading it. The rows keep their unread look until the
  // next visit, since the list is not reloaded here.
  const unread = list.data?.pages[0]?.unread ?? 0
  useEffect(() => {
    if (unread === 0) return
    call('notifications_read').then(() => client.invalidateQueries({ queryKey: ['session'] }))
  }, [unread, client])

  const items = list.data?.pages.flatMap((page) => page.notifications) ?? []
  return (
    <>
      <PageHeader title="Notifications" />
      {list.isLoading ? (
        <Loading />
      ) : list.isError ? (
        <ErrorNote className="m-4">{errorMessage(list.error)}</ErrorNote>
      ) : items.length === 0 ? (
        <Empty title="All quiet" icon={<Bell className="size-5" />}>
          Replies, likes, mentions, new followers and group invitations show up here.
        </Empty>
      ) : (
        <>
          {items.map((n) => {
            const shape = describe(n, viewer.baseURL)
            return (
              <Link
                key={n.id}
                to={shape.to}
                className={cx('flex gap-3 border-b border-line px-4 py-3.5 transition-colors hover:bg-sunken/60', !n.read && 'bg-accent-soft/45')}
              >
                <span className="relative size-10 shrink-0 self-start">
                  <Avatar person={n.actor} size={40} />
                  <span className="absolute -right-1.5 -bottom-1 flex size-5.5 items-center justify-center rounded-full bg-surface shadow-sm ring-1 ring-line [&>svg]:size-3.5">
                    {shape.icon}
                  </span>
                </span>
                <span className="min-w-0 flex-1">
                  <span className="block">
                    {shape.text} <span className="text-[13px] text-muted">· {timeAgo(n.created_at)}</span>
                  </span>
                  {shape.excerpt && <span className="mt-0.5 line-clamp-2 text-sm text-muted">{shape.excerpt}</span>}
                </span>
              </Link>
            )
          })}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}
    </>
  )
}
