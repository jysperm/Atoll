import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, ExternalLink, Eye, EyeOff, Lock, Quote as QuoteIcon } from 'lucide-react'
import { ApiError, call, errorMessage, useRefresh } from '../lib/api'
import { useDrafts } from '../lib/chat'
import { cx, hostOf, itemPath, shortURL } from '../lib/format'
import { t } from '../lib/i18n'
import type { Person, Post, Thread, ThreadReply } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Composer } from './Composer'
import { DraftReview } from './DraftReview'
import { FocusPost, PostRow, canReply } from './PostCard'
import { PostInsightsLine } from './PostInsights'
import { ReactorSummary } from './Reactions'
import { Badge, Button, Empty, ErrorNote, Loading, Spinner, Tile, useToast } from './ui'

export function useThread(url: string, enabled = true) {
  const viewer = useViewer()
  return useQuery({
    queryKey: ['thread', url, viewer.owner],
    queryFn: () => call<Thread>(viewer.owner ? 'post_get' : 'public_thread', { url }),
    enabled: !!url && enabled,
    retry: false,
  })
}

// A post with what it replies to and the replies to it, the same on its own
// page and in the right column.
export function ThreadView({ url, onGone }: { url: string; onGone: () => void }) {
  const viewer = useViewer()
  const thread = useThread(url, viewer.owner || itemPath(url, viewer.baseURL).startsWith('/posts/'))
  const composer = useRef<HTMLDivElement>(null)
  const draft = useDrafts().data?.find((d) => d.post.url === url)

  if (thread.isLoading) return <Loading />
  if (!thread.data) {
    const missing = !thread.error || (thread.error instanceof ApiError && (thread.error.status === 404 || thread.error.status === 403))
    return missing ? (
      <Empty title={t.thread.missing}>{t.thread.missingText}</Empty>
    ) : (
      <ErrorNote className="m-4">{errorMessage(thread.error)}</ErrorNote>
    )
  }
  const { post, ancestors = [], replies } = thread.data
  const topmost = ancestors[0] ?? post
  return (
    <>
      {ancestors.length > 0 && (
        <div className="px-4 pt-3.5">
          {ancestors.map((ancestor, i) => (
            <PostRow key={ancestor.url} post={ancestor} connected underParent={i > 0 || ancestor !== topmost} />
          ))}
        </div>
      )}
      <FocusPost post={post} onDeleted={onGone} onReply={() => composer.current?.querySelector('textarea')?.focus()} />
      <ReactorSummary post={post} />
      {viewer.owner && post.mine && !post.deleted && <PostInsightsLine url={post.url} />}
      {draft && (
        <div className="border-b border-line px-4 py-3">
          <DraftReview draft={draft} />
        </div>
      )}
      {viewer.owner && !post.deleted && canReply(post) && (
        <div ref={composer} className="border-b border-line">
          <Composer replyTo={post} />
        </div>
      )}
      {replies.length === 0 ? (
        <div className="px-4 py-10 text-center text-sm text-muted">{t.thread.noReplies}</div>
      ) : (
        <Replies replies={replies} post={post} />
      )}
    </>
  )
}

const replyKey = (reply: ThreadReply) => reply.mention_id ?? reply.post?.url ?? reply.url

// What waits for the owner comes first; what they hid goes last, folded,
// since it is not part of the conversation others see.
function Replies({ replies, post }: { replies: ThreadReply[]; post: Post }) {
  const [open, setOpen] = useState(false)
  const pending = replies.filter((r) => r.status === 'pending')
  const hidden = replies.filter((r) => r.status === 'hidden')
  const shown = replies.filter((r) => r.status !== 'pending' && r.status !== 'hidden')
  return (
    <>
      {[...pending, ...shown].map((reply) => (
        <ReplyEntry key={replyKey(reply)} reply={reply} post={post} />
      ))}
      {hidden.length > 0 && (
        <>
          <button
            type="button"
            onClick={() => setOpen((v) => !v)}
            aria-expanded={open}
            className="flex w-full items-center gap-3 border-b border-line px-4 py-3 text-left text-[13px] text-muted transition-colors hover:bg-sunken/50 hover:text-ink"
          >
            <span className="flex w-9 shrink-0 justify-center">
              <EyeOff className="size-4" />
            </span>
            {t.thread.hiddenReplies(hidden.length)}
            <ChevronDown className={cx('size-4 transition-transform', open && 'rotate-180')} />
          </button>
          {open && hidden.map((reply) => <ReplyEntry key={replyKey(reply)} reply={reply} post={post} />)}
        </>
      )}
    </>
  )
}

function AuthorBadge({ of, author }: { of: Post; author: Person }) {
  return of.author.domain === author.domain ? <Badge tone="accent">{t.thread.author}</Badge> : null
}

// A hidden entry is shown only among the hidden ones, which say so once.
function ReplyEntry({ reply, post }: { reply: ThreadReply; post: Post }) {
  const viewer = useViewer()
  const refresh = useRefresh()
  const toast = useToast()
  const [all, setAll] = useState(false)
  const rest = useThread(reply.post?.url ?? '', all)
  const hidden = reply.status === 'hidden'
  const pending = reply.status === 'pending'

  const moderate = async (action: 'approve' | 'hide' | 'show') => {
    try {
      await call('mention_moderate', { mention_id: reply.mention_id, action })
      await refresh('thread')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  // The owner decides what is listed under their own post. Visitors never
  // receive hidden or pending entries at all.
  const canModerate = viewer.owner && post.mine && !!reply.mention_id

  if (reply.post) {
    const loaded = rest.data?.replies.flatMap((r) => (r.rel === 'reply' && r.post ? [r.post] : []))
    const nested = loaded ?? reply.replies ?? []
    // A visitor gets only the replies this instance holds. The author of the
    // reply has them all.
    const elsewhere = !viewer.owner && !reply.post.mine
    const more = loaded ? 0 : elsewhere ? Math.max((reply.post.counts?.replies ?? 0) - nested.length, 0) : (reply.more ?? 0)
    const lines = nested.length + (more > 0 ? 1 : 0)
    return (
      <div className={cx('border-b border-line px-4 pt-3.5 pb-2.5', hidden && 'opacity-60')}>
        <PostRow
          post={reply.post}
          size="reply"
          connected={lines > 0}
          underParent={reply.rel === 'reply'}
          omitQuoteURL={reply.rel === 'quote' ? post.url : undefined}
          above={
            reply.rel === 'quote' && (
              <span className="flex items-center gap-1.5">
                <QuoteIcon className="size-3.5 shrink-0" />
                {t.thread.quoted}
              </span>
            )
          }
          badge={<AuthorBadge of={post} author={reply.post.author} />}
          menuItems={[
            canModerate && !hidden && { label: t.thread.hide, icon: <EyeOff />, onSelect: () => moderate('hide') },
            canModerate && hidden && { label: t.thread.show, icon: <Eye />, onSelect: () => moderate('show') },
          ]}
        />
        {nested.map((child, i) => (
          <Branch key={child.url} last={i === lines - 1}>
            <PostRow post={child} size="nested" underParent badge={<AuthorBadge of={post} author={child.author} />} className="pb-2" />
          </Branch>
        ))}
        {more > 0 && (
          <Branch last>
            {elsewhere ? (
              <a href={reply.post.url} className="flex h-7 items-center text-sm font-medium text-accent hover:underline">
                {t.thread.moreRepliesOn(more, hostOf(reply.post.url))}
              </a>
            ) : (
              <button type="button" disabled={rest.isFetching} onClick={() => setAll(true)} className="flex h-7 items-center gap-2 text-sm font-medium text-accent hover:underline">
                {t.thread.moreReplies(more)}
                {rest.isFetching && <Spinner className="size-4" />}
              </button>
            )}
          </Branch>
        )}
      </div>
    )
  }
  if (!reply.url) return null
  return (
    <div className={cx('border-b border-line', hidden && 'opacity-60')}>
      <a href={reply.url} target="_blank" rel="noopener noreferrer nofollow ugc" className="flex items-center gap-3 px-4 py-3.5 transition-colors hover:bg-sunken/50">
        <Tile size={36} className="bg-sunken text-muted">
          <ExternalLink className="size-4" />
        </Tile>
        <span className="min-w-0">
          <span className="block truncate font-medium">{reply.title || shortURL(reply.url)}</span>
          <span className="block truncate text-[13px] text-muted">
            {(reply.rel === 'reply' ? t.thread.repliedOn : reply.rel === 'quote' ? t.thread.quotedOn : t.thread.mentionedOn)(reply.title ? shortURL(reply.url) : hostOf(reply.url))}
          </span>
        </span>
      </a>
      {canModerate && (
        <div className="flex flex-wrap items-center gap-2 px-4 pb-3.5 pl-16 text-[13px]">
          {pending && (
            <span className="mr-1 inline-flex items-center gap-1.5 text-muted">
              <Lock className="size-3" /> {t.thread.onlyYouSee}
            </span>
          )}
          {pending && (
            <Button size="sm" onClick={() => moderate('approve')}>
              {t.thread.approve}
            </Button>
          )}
          {hidden ? (
            <Button size="sm" onClick={() => moderate('show')}>
              <Eye className="size-3.5" /> {t.thread.showShort}
            </Button>
          ) : (
            <Button size="sm" variant="ghost" onClick={() => moderate('hide')}>
              <EyeOff className="size-3.5" /> {pending ? t.thread.dismiss : t.thread.hideShort}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

// A reply to a reply, joined to the line that comes down from the first one.
function Branch({ last, children }: { last: boolean; children: React.ReactNode }) {
  return (
    <div className="relative pl-12">
      <span aria-hidden className="absolute top-0 left-[17px] h-3.5 w-5 rounded-bl-xl border-b-2 border-l-2 border-line" />
      {!last && <span aria-hidden className="absolute inset-y-0 left-[17px] w-0.5 bg-line" />}
      {children}
    </div>
  )
}
