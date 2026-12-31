import { Fragment, useCallback, useEffect } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, AtSign, Bell, Bot, Globe, Link2, MessageCircle, Quote, SmilePlus, UserPlus, UsersRound } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { useDrafts } from '../lib/chat'
import { cx, displayName, groupName, groupPath, hostOf, names, personPath, previewText, timeAgo } from '../lib/format'
import { t } from '../lib/i18n'
import { closeShown, onWorker } from '../lib/push'
import type { Notification, NotificationList } from '../lib/types'
import { PostLink, useSidePost } from '../lib/side'
import { useViewer } from '../lib/viewer'
import { DraftReview } from '../components/DraftReview'
import { GroupIcon } from '../components/GroupIcon'
import { LoadMore } from '../components/Layout'
import { ReactorLine } from '../components/Reactions'
import { Avatar, Empty, ErrorNote, Loading, PageHeader, Tile } from '../components/ui'

interface Shape {
  icon: React.ReactNode
  text: React.ReactNode
  excerpt?: string
  // An address in the interface, or the URL of a post.
  to?: string
}

// Puts the parts of a sentence where it names them, as in "{who} replied to you".
function fill(sentence: string, parts: Record<string, React.ReactNode>): React.ReactNode {
  return sentence.split(/\{(\w+)\}/).map((piece, i) => <Fragment key={i}>{i % 2 ? parts[piece] : piece}</Fragment>)
}

function describe(n: Notification, baseURL: string): Shape {
  const { sentences } = t.notifications
  const who = <b className="font-semibold">{displayName(n.actor)}</b>
  const group = n.group ? <b className="font-semibold">{groupName(n.group)}</b> : sentences.aGroup
  const postTo = (n.post ?? n.target)?.url
  const groupTo = n.group ? groupPath(n.group.url, baseURL) : '/groups'
  switch (n.kind) {
    case 'reply':
    case 'mention':
      if (n.post && n.agents === 'ask') return { icon: <Bot />, text: fill(sentences.askedAgent, { who }), excerpt: previewText(n.post), to: postTo }
      if (n.post && n.agents === 'none') return { icon: <MessageCircle />, text: fill(sentences.wantsYou, { who }), excerpt: previewText(n.post), to: postTo }
      if (n.kind === 'mention') return { icon: <AtSign />, text: fill(sentences.mentioned, { who }), excerpt: n.post && previewText(n.post), to: postTo }
      return { icon: <MessageCircle />, text: fill(sentences.replied, { who }), excerpt: n.post && previewText(n.post), to: postTo }
    case 'quote':
      return { icon: <Quote />, text: fill(sentences.quoted, { who }), excerpt: n.post && previewText(n.post), to: postTo }
    case 'reaction':
      return {
        icon: <SmilePlus />,
        text: t.notifications.reacted(names((n.reactors ?? []).map((r) => r.person)), (text) => <b className="font-semibold">{text}</b>),
        excerpt: n.target && previewText(n.target),
        to: n.target?.url,
      }
    case 'follow':
      return { icon: <UserPlus />, text: fill(sentences.followed, { who }), to: personPath(n.actor.domain) }
    case 'moved':
      return { icon: <ArrowRightLeft />, text: fill(sentences.moved, { who, domain: n.moved_to }), to: n.moved_to && personPath(n.moved_to) }
    case 'invite':
      return { icon: <UsersRound />, text: fill(sentences.invited, { who, group }), to: groupTo }
    case 'join_request':
      return { icon: <UsersRound />, text: fill(sentences.askedToJoin, { who, group }), to: groupTo }
    case 'member_joined':
      return { icon: <UsersRound />, text: fill(sentences.joined, { who, group }), to: groupTo }
    case 'member_left':
      return { icon: <UsersRound />, text: fill(sentences.left, { who, group }), to: groupTo }
    case 'group_joined':
      return { icon: <UsersRound />, text: fill(sentences.youJoined, { group }), to: groupTo }
    case 'outside_mention':
      return {
        icon: <Link2 />,
        text: fill(sentences.linked, { who: <b className="font-semibold">{n.url ? hostOf(n.url) : sentences.aPage}</b> }),
        excerpt: n.target && previewText(n.target),
        to: n.target?.url,
      }
    default:
      return { icon: <Bell />, text: <>{who}: {n.kind}</>, to: postTo }
  }
}

// Whom or what a notification comes from.
function Face({ of: n }: { of: Notification }) {
  if (n.reactors) return <ReactorLine reactors={n.reactors} />
  if (n.kind === 'group_joined' && n.group) return <GroupIcon group={n.group} size={30} />
  if (n.kind === 'outside_mention') {
    return (
      <Tile size={30} className="bg-sunken text-muted">
        <Globe className="size-4" />
      </Tile>
    )
  }
  return <Avatar person={n.actor} size={30} />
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
  const newest = list.data?.pages[0]
  useEffect(() => {
    if (!newest?.unread) return
    call('notifications_read').then(() => client.invalidateQueries({ queryKey: ['session'] }))
  }, [newest, client])
  useEffect(() => void closeShown(), [newest])
  useEffect(() => onWorker('clicked', () => void client.invalidateQueries({ queryKey: ['notifications'] })), [client])

  const drafts = useDrafts().data ?? []
  // Answers to review are on top instead, until they are dealt with.
  const items = list.data?.pages.flatMap((page) => page.notifications).filter((n) => n.kind !== 'agent_draft') ?? []
  return (
    <>
      <PageHeader title={t.nav.notifications} />
      {drafts.map((draft) => (
        <div
          key={draft.post.url}
          className={cx('border-b border-line transition-colors has-[>a:hover]:bg-sunken/60', openURL === draft.post.url && 'bg-sunken')}
        >
          <PostLink url={draft.post.url} className="flex gap-2.5 px-4 pt-3.5 pb-2.5">
            <Avatar person={draft.post.author} size={30} />
            <span className="line-clamp-3 min-w-0 self-center text-sm text-soft">
              <b className="font-semibold text-ink">{displayName(draft.post.author)}</b> {previewText(draft.post)}
            </span>
          </PostLink>
          <DraftReview draft={draft} className="mr-4 mb-3.5 ml-14" />
        </div>
      ))}
      {list.isLoading ? (
        <Loading />
      ) : list.isError ? (
        <ErrorNote className="m-4">{errorMessage(list.error)}</ErrorNote>
      ) : items.length === 0 && drafts.length > 0 ? null : items.length === 0 ? (
        <Empty title={t.notifications.empty} icon={<Bell className="size-5" />}>
          {t.notifications.emptyText}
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
                  <Face of={n} />
                  <span className="mt-1.5 block">
                    {shape.text} <span className="text-[13px] whitespace-nowrap text-muted">· {timeAgo(n.created_at)}</span>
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
