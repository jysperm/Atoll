import { useCallback, useEffect } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, AtSign, Bell, Link2, MessageCircle, Quote, SmilePlus, UserPlus, UsersRound } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { cx, displayName, groupPath, hostOf, names, personPath, plainText, timeAgo } from '../lib/format'
import type { Notification, NotificationList } from '../lib/types'
import { PostLink, useSidePost } from '../lib/side'
import { useViewer } from '../lib/viewer'
import { LoadMore } from '../components/Layout'
import { ReactorLine } from '../components/Reactions'
import { Avatar, Empty, ErrorNote, Loading, PageHeader } from '../components/ui'

interface Shape {
  icon: React.ReactNode
  text: React.ReactNode
  excerpt?: string
  // An address in the interface, or the URL of a post.
  to?: string
}

function describe(n: Notification, baseURL: string): Shape {
  const who = <b className="font-semibold">{displayName(n.actor)}</b>
  const group = n.group ? <b className="font-semibold">{n.group.name || hostOf(n.group.url)}</b> : 'a group'
  const postTo = (n.post ?? n.target)?.url
  const groupTo = n.group ? groupPath(n.group.url, baseURL) : '/groups'
  switch (n.kind) {
    case 'reply':
      return { icon: <MessageCircle />, text: <>{who} replied to you</>, excerpt: n.post && (n.post.title || plainText(n.post)), to: postTo }
    case 'mention':
      return { icon: <AtSign />, text: <>{who} mentioned you</>, excerpt: n.post && (n.post.title || plainText(n.post)), to: postTo }
    case 'quote':
      return { icon: <Quote />, text: <>{who} quoted your post</>, excerpt: n.post && (n.post.title || plainText(n.post)), to: postTo }
    case 'reaction':
      return {
        icon: <SmilePlus />,
        text: (
          <>
            <b className="font-semibold">{names((n.reactors ?? []).map((r) => r.person))}</b> reacted to your post
          </>
        ),
        excerpt: n.target && (n.target.title || plainText(n.target)),
        to: n.target?.url,
      }
    case 'follow':
      return { icon: <UserPlus />, text: <>{who} followed you</>, to: personPath(n.actor.domain) }
    case 'moved':
      return { icon: <ArrowRightLeft />, text: <>{who} has moved to {n.moved_to}. Follow them there to keep up.</>, to: n.moved_to && personPath(n.moved_to) }
    case 'invite':
      return { icon: <UsersRound />, text: <>{who} invited you to {group}</>, to: groupTo }
    case 'join_request':
      return { icon: <UsersRound />, text: <>{who} asked to join {group}</>, to: groupTo }
    case 'member_joined':
      return { icon: <UsersRound />, text: <>{who} joined {group}</>, to: groupTo }
    case 'member_left':
      return { icon: <UsersRound />, text: <>{who} left {group}</>, to: groupTo }
    case 'group_joined':
      return { icon: <UsersRound />, text: <>You are now a member of {group}</>, to: groupTo }
    case 'outside_mention':
      return {
        icon: <Link2 />,
        text: (
          <>
            <b className="font-semibold">{n.url ? hostOf(n.url) : 'A page'}</b> linked to your post. It is waiting for your approval.
          </>
        ),
        excerpt: n.target && (n.target.title || plainText(n.target)),
        to: n.target?.url,
      }
    default:
      return { icon: <Bell />, text: <>{who}: {n.kind}</>, to: postTo }
  }
}

export function NotificationsPage() {
  const viewer = useViewer()
  const client = useQueryClient()
  const { url: openURL } = useSidePost()
  const list = useInfiniteQuery({
    queryKey: ['notifications'],
    queryFn: ({ pageParam }) => call<NotificationList>('notifications_list', { before: pageParam || undefined }),
    initialPageParam: '',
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
          Replies, reactions, mentions, new followers and group invitations show up here.
        </Empty>
      ) : (
        <>
          {items.map((n) => {
            const shape = describe(n, viewer.baseURL)
            const row = cx(
              'flex gap-3 border-b border-line px-4 py-3.5 transition-colors hover:bg-sunken/60',
              openURL && openURL === shape.to ? 'bg-sunken' : !n.read && 'bg-accent-soft/50',
            )
            const content = (
              <>
                <span className="flex w-10 shrink-0 justify-center pt-1 text-accent [&>svg]:size-[18px]">{shape.icon}</span>
                <span className="min-w-0 flex-1">
                  {n.reactors ? <ReactorLine reactors={n.reactors} /> : <Avatar person={n.actor} size={30} />}
                  <span className="mt-1.5 block">
                    {shape.text} <span className="text-[13px] text-muted">· {timeAgo(n.created_at)}</span>
                  </span>
                  {shape.excerpt && <span className="line-clamp-2 text-sm text-muted">{shape.excerpt}</span>}
                </span>
              </>
            )
            return shape.to?.startsWith('/') ? (
              <Link key={n.id} to={shape.to} className={row}>
                {content}
              </Link>
            ) : shape.to ? (
              <PostLink key={n.id} url={shape.to} className={row}>
                {content}
              </PostLink>
            ) : (
              <div key={n.id} className={row}>
                {content}
              </div>
            )
          })}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}
    </>
  )
}
