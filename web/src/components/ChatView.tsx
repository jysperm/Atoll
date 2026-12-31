import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { BotOff, Lock, Reply, X } from 'lucide-react'
import { errorMessage } from '../lib/api'
import { parentOf, standing, useChat } from '../lib/chat'
import { cx, displayName, fullTime, previewText, timeAgo } from '../lib/format'
import { t } from '../lib/i18n'
import type { AgentDraft, Person, Post } from '../lib/types'
import { Composer } from './Composer'
import { DraftReview } from './DraftReview'
import { PersonAnchor } from './PersonAnchor'
import { AssistedMark, Body, canReply, PostMenu, useAgentWork } from './PostCard'
import { Reactions } from './Reactions'
import { Avatar, Empty, IconButton, Loading, useKeyboard } from './ui'

// ChatView shows the conversation a post belongs to from its first post on, by
// time. It fills the page or the right column, which is a flex column.
export function ChatView({ url }: { url: string }) {
  const client = useQueryClient()
  const chat = useChat(url)
  const [chosen, setChosen] = useState<string>()
  const list = useRef<HTMLDivElement>(null)
  const posts = chat.data?.posts ?? []
  const newest = posts.at(-1)
  const seen = useRef<string>(undefined)

  const jump = (to: string) => list.current?.querySelector(`[data-post="${CSS.escape(to)}"]`)?.scrollIntoView({ block: 'center' })
  useEffect(() => {
    if (!newest) return
    const scroller = list.current?.closest('aside') ?? document.documentElement
    const first = seen.current === undefined
    // Someone reading further up is not taken away from there by a new message.
    const near = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 600
    seen.current = newest.url
    // After the page has gone to its top, as it does when its address changes.
    const frame = requestAnimationFrame(() => {
      if (first && url !== chat.data?.url && url !== newest.url) jump(url)
      else if (first ? newest.visibility === 'restricted' : near || newest.mine) scroller.scrollTo(0, scroller.scrollHeight)
    })
    // Loading it was reading it. A list of notifications beside it keeps its unread look until the next visit.
    void client.invalidateQueries({ queryKey: ['session'] })
    void client.invalidateQueries({ queryKey: ['chats'] })
    void client.invalidateQueries({ queryKey: ['notifications'], refetchType: 'none' })
    return () => cancelAnimationFrame(frame)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [newest?.url])

  if (chat.isLoading) return <Loading />
  if (!chat.data || !newest) return <Empty title={t.thread.missing}>{chat.error ? errorMessage(chat.error) : t.thread.missingText}</Empty>

  const others = chat.data.with
  const byURL = new Map(posts.map((post) => [post.url, post]))
  // A public reply to a post of one's own tells nobody, so there it goes to
  // the latest by someone else, unless the owner has said something about agents since.
  const target = byURL.get(chosen ?? '') ?? posts.findLast((post) => !post.mine || post.visibility === 'restricted' || post.agents) ?? newest
  const drafts = chat.data.drafts ?? []
  const entries: { at: string; post?: Post; draft?: AgentDraft }[] = [
    ...posts.map((post) => ({ at: post.published_at, post })),
    ...drafts.map((draft) => ({ at: draft.created_at, draft })),
  ].sort((a, b) => Date.parse(a.at) - Date.parse(b.at))
  let last: Post | undefined
  return (
    <>
      <div ref={list} className="flex-1 px-4 py-5">
        {chat.data.earlier && <Line>{t.chat.earlier}</Line>}
        {entries.map(({ post, draft }) => {
          const before = last
          if (draft) {
            return (
              <div key={'draft:' + draft.post.url} className="mt-3 flex flex-col items-end">
                <div className="w-[85%]">
                  {before?.url !== draft.post.url && <Quoted post={draft.post} onClick={() => jump(draft.post.url)} />}
                  <DraftReview draft={draft} />
                </div>
              </div>
            )
          }
          last = post!
          const goesOn = before?.author.domain === post!.author.domain && before.agents !== 'none'
          return (
            <Message
              key={post!.url}
              post={post!}
              goesOn={goesOn}
              named={others.length > 1}
              apart={post!.visibility === 'restricted' && posts[0].visibility === 'public'}
              quoted={quotedIn(posts, post!)}
              onJump={jump}
              onReply={canReply(post!) ? () => {
                setChosen(post!.url)
                list.current?.parentElement?.querySelector<HTMLElement>('[data-chat-input] textarea')?.focus()
              } : undefined}
            />
          )
        })}
      </div>
      {canReply(target) && (
        <Bottom>
          {(chosen || others.length > 1) && (
            <div className="flex items-center gap-2 px-4 pt-2.5 text-[13px] text-muted">
              <Reply className="size-3.5 shrink-0" aria-hidden />
              <span className="min-w-0 flex-1 truncate">
                <b className="font-medium text-soft">{displayName(target.author)}</b> {previewText(target)}
              </span>
              {chosen && (
                <IconButton label={t.common.cancel} onClick={() => setChosen(undefined)} className="-my-2 -mr-2">
                  <X className="size-4" />
                </IconButton>
              )}
            </div>
          )}
          <Circle target={target} people={others} />
          <Composer
            replyTo={target}
            chat={{ key: chat.data.url, standing: standing(posts, target) }}
            placeholder={t.chat.placeholder}
            onDone={() => setChosen(undefined)}
          />
        </Bottom>
      )}
    </>
  )
}

// What a message answers is shown when that is not clear from its place: right
// above it, or answered by the same author's message above it as well.
function quotedIn(posts: Post[], post: Post): Post | undefined {
  const parent = parentOf(post)
  const above = posts[posts.indexOf(post) - 1]
  if (!parent || above?.url === parent) return undefined
  if (above && above.author.domain === post.author.domain && parentOf(above) === parent) return undefined
  return posts.find((p) => p.url === parent)
}

// apart: fewer people can see it than the conversation.
function Message(props: { post: Post; goesOn: boolean; named: boolean; apart: boolean; quoted?: Post; onJump: (url: string) => void; onReply?: () => void }) {
  const { post, goesOn, named, apart, quoted, onJump, onReply } = props
  const [shown, agentLines] = useAgentWork(post)
  const reacted = !!post.counts?.reactions?.length || !!post.my_reaction || !!post.counts?.private
  return (
    <div data-post={post.url} className={goesOn ? 'mt-1' : 'mt-3 first:mt-0'}>
      <div className={cx('group flex gap-2.5', post.mine && 'flex-row-reverse')}>
        {!post.mine && (
          <span className="w-7 shrink-0">
            {!goesOn && (
              <PersonAnchor person={post.author} label={displayName(post.author)} className="flex">
                <Avatar person={post.author} size={28} />
              </PersonAnchor>
            )}
          </span>
        )}
        <div className={cx('flex max-w-[85%] min-w-0 flex-col', post.mine ? 'items-end' : 'items-start')}>
          {named && !post.mine && !goesOn && <span className="mb-1 px-1 text-[13px] font-medium text-soft">{displayName(post.author)}</span>}
          <div className={cx('max-w-full min-w-0 rounded-2xl px-3.5 py-2.5', post.mine ? 'bg-accent-soft' : 'bg-sunken')}>
            {quoted && <Quoted post={quoted} onClick={() => onJump(quoted.url)} />}
            <div className="mb-1 space-y-0.5 text-[13px] text-muted empty:hidden">{agentLines}</div>
            <Body post={shown} underParent whole />
          </div>
          <div className={cx('flex min-h-7 items-center gap-1.5 px-1 text-[12.5px] text-muted', post.mine && 'flex-row-reverse')}>
            <time dateTime={post.published_at} title={fullTime(post.published_at)}>
              {timeAgo(post.published_at)}
            </time>
            {post.modified_at && post.modified_at !== post.published_at && <span title={fullTime(post.modified_at)}>{t.post.edited}</span>}
            {apart && <Lock className="size-3.5 shrink-0" aria-label={t.common.notPublic} />}
            <AssistedMark post={post} />
            <span className={cx('-my-1 flex flex-wrap items-center', !reacted && 'opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100 has-aria-expanded:opacity-100 pointer-coarse:opacity-100')}>
              {onReply && (
                <IconButton label={t.post.reply} onClick={onReply} className="size-8">
                  <Reply className="size-4" />
                </IconButton>
              )}
              <Reactions post={post} />
              <PostMenu post={post} />
            </span>
          </div>
        </div>
      </div>
      {post.agents === 'none' && (
        <Line>
          <BotOff className="mr-1 inline size-3.5 align-[-2px]" aria-hidden /> {t.chat.peopleOnly(post.mine ? undefined : displayName(post.author))}
        </Line>
      )}
    </div>
  )
}

function Line({ children }: { children: React.ReactNode }) {
  return <p className="my-3 text-center text-[13px] text-balance text-muted">{children}</p>
}

function Quoted({ post, onClick }: { post: Post; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} className="mb-1.5 block w-full border-l-2 border-accent/50 pl-2.5 text-left text-[13px] leading-[18px] text-muted hover:text-ink">
      <span className="block truncate font-medium">{displayName(post.author)}</span>
      <span className="line-clamp-2">{previewText(post)}</span>
    </button>
  )
}

// Who can see what is written here, unless everyone can.
function Circle({ target, people }: { target: Post; people: Person[] }) {
  if (target.visibility !== 'restricted' || target.group) return null
  const kind = target.audience?.kind
  const name = (domain: string) => displayName(people.find((p) => p.domain === domain) ?? { domain })
  const text = !target.mine
    ? t.chat.onlyVisibleTo(displayName(target.author))
    : kind === 'direct'
      ? t.chat.onlyVisibleTo(t.common.list((target.audience?.to ?? []).map(name)))
      : kind === 'self'
        ? t.thread.onlyYouSee
        : t.composer.sameAudience
  return (
    <p className="-mb-1 flex items-center gap-1.5 px-4 pt-2.5 text-[12.5px] text-muted">
      <Lock className="size-3 shrink-0" aria-hidden /> <span className="truncate">{text}</span>
    </p>
  )
}

function Bottom({ children }: { children: React.ReactNode }) {
  const typing = useKeyboard()
  const box = useRef<HTMLDivElement>(null)
  // The latest messages stay in view while the input grows.
  useEffect(() => {
    const el = box.current!
    let height = el.offsetHeight
    const observer = new ResizeObserver(() => {
      const scroller = el.closest('aside') ?? document.documentElement
      if (el.offsetHeight > height) scroller.scrollBy(0, el.offsetHeight - height)
      height = el.offsetHeight
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [])
  return (
    <div ref={box} data-chat-input className={cx('sticky z-10 border-t border-line bg-surface md:bottom-0', typing ? 'bottom-0' : 'bottom-[calc(3.25rem+env(safe-area-inset-bottom))]')}>
      {children}
    </div>
  )
}
