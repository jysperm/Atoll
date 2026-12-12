import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, ExternalLink, Eye, EyeOff, Heart, Repeat2 } from 'lucide-react'
import { ApiError, call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, hostOf, plural, shortURL } from '../lib/format'
import type { Person, Thread, ThreadReply } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Composer } from '../components/Composer'
import { PostCard } from '../components/PostCard'
import { Avatar, Badge, Button, Empty, ErrorNote, IconButton, Loading, PageHeader, useToast } from '../components/ui'

export function ThreadPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const params = useParams()
  const [search] = useSearchParams()
  const localID = params.id
  const id = localID ? `${viewer.baseURL}/p/${localID}` : (search.get('id') ?? '')

  const thread = useQuery({
    queryKey: ['thread', id, viewer.owner],
    queryFn: () => (viewer.owner ? call<Thread>('post_get', { id }) : call<Thread>('public_thread', { id: localID })),
    enabled: !!id && (viewer.owner || !!localID),
    retry: false,
  })

  const back = (
    <IconButton label="Back" className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate(viewer.owner ? '/home' : '/'))}>
      <ArrowLeft className="size-5" />
    </IconButton>
  )

  if (thread.isLoading) {
    return (
      <>
        <PageHeader title="Post" back={back} />
        <Loading />
      </>
    )
  }
  if (thread.isError || !thread.data) {
    const missing = thread.error instanceof ApiError && (thread.error.status === 404 || thread.error.status === 403)
    return (
      <>
        <PageHeader title="Post" back={back} />
        {missing || !thread.error ? (
          <Empty title="This post is not available">It may have been deleted, or it is not shared with you.</Empty>
        ) : (
          <ErrorNote className="m-4">{errorMessage(thread.error)}</ErrorNote>
        )}
      </>
    )
  }

  const { post, ancestors = [], replies } = thread.data
  const moderating = viewer.owner && post.mine
  const conversation = replies.filter((r) => r.rel !== 'like' && r.rel !== 'repost')
  const likes = replies.filter((r) => r.rel === 'like' && r.post)
  const reposts = replies.filter((r) => r.rel === 'repost' && r.post)

  return (
    <>
      <PageHeader title={post.title || 'Post'} back={back} />
      {ancestors.map((ancestor) => (
        <PostCard key={ancestor.id} post={ancestor} variant="nested" connected inThread />
      ))}
      <PostCard post={post} variant="focus" />

      {viewer.owner && !post.deleted && (
        <div className="border-b border-line">
          <Composer replyTo={post} />
        </div>
      )}

      {(likes.length > 0 || reposts.length > 0) && (
        <div className="space-y-2 border-b border-line px-4 py-3">
          {reposts.length > 0 && <Reactors icon={<Repeat2 className="size-4 text-repost" />} verb="Reposted by" people={reposts.map((r) => r.post!.author)} />}
          {likes.length > 0 && <Reactors icon={<Heart className="size-4 fill-current text-like" />} verb="Liked by" people={likes.map((r) => r.post!.author)} />}
        </div>
      )}

      {conversation.length === 0 ? (
        <div className="px-4 py-10 text-center text-sm text-muted">No replies yet.</div>
      ) : (
        conversation.map((reply) => <ReplyEntry key={reply.mention_id ?? reply.url ?? reply.post?.id} reply={reply} moderating={moderating} />)
      )}
    </>
  )
}

function Reactors({ icon, verb, people }: { icon: React.ReactNode; verb: string; people: Person[] }) {
  const unique = [...new Map(people.map((p) => [p.domain, p])).values()]
  return (
    <div className="flex items-center gap-2 text-sm text-muted">
      {icon}
      <span className="flex -space-x-1.5">
        {unique.slice(0, 6).map((person) => (
          <Avatar key={person.domain} person={person} size={20} className="ring-2 ring-surface" />
        ))}
      </span>
      <span className="min-w-0 truncate">
        {verb} {unique.slice(0, 2).map(displayName).join(', ')}
        {unique.length > 2 && ` and ${plural(unique.length - 2, 'other')}`}
      </span>
    </div>
  )
}

function ReplyEntry({ reply, moderating }: { reply: ThreadReply; moderating: boolean }) {
  const refresh = useRefresh()
  const toast = useToast()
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
  const canModerate = moderating && !!reply.mention_id

  if (reply.post) {
    return (
      <div className={cx('border-b border-line', hidden && 'opacity-60')}>
        <PostCard
          post={reply.post}
          variant="nested"
          inThread={reply.rel === 'reply'}
          note={hidden ? <Badge>Hidden from visitors</Badge> : undefined}
          menuItems={[
            canModerate && !hidden && { label: 'Hide from this thread', icon: <EyeOff />, onSelect: () => moderate('hide') },
            canModerate && hidden && { label: 'Show in this thread', icon: <Eye />, onSelect: () => moderate('show') },
          ]}
        />
      </div>
    )
  }
  if (!reply.url) return null
  return (
    <div className="border-b border-line">
      <a href={reply.url} target="_blank" rel="noopener noreferrer nofollow ugc" className="flex items-center gap-3 px-4 py-3.5 transition-colors hover:bg-sunken/50">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-sunken text-muted">
          <ExternalLink className="size-4.5" />
        </span>
        <span className="min-w-0">
          <span className="block truncate font-medium">{reply.title || shortURL(reply.url)}</span>
          <span className="block truncate text-[13px] text-muted">
            {reply.rel === 'reply' ? 'Replied' : 'Mentioned this'} on {hostOf(reply.url)}
          </span>
        </span>
      </a>
      {canModerate && (
        <div className="flex flex-wrap items-center gap-2 px-4 pb-3.5 pl-17 text-[13px]">
          {pending && <Badge tone="accent">Waiting for your approval</Badge>}
          {hidden && <Badge>Hidden from visitors</Badge>}
          {pending && (
            <Button size="sm" variant="primary" onClick={() => moderate('approve')}>
              Show under this post
            </Button>
          )}
          {hidden ? (
            <Button size="sm" onClick={() => moderate('show')}>
              <Eye className="size-3.5" /> Show
            </Button>
          ) : (
            <Button size="sm" variant="ghost" onClick={() => moderate('hide')}>
              <EyeOff className="size-3.5" /> {pending ? 'Dismiss' : 'Hide'}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}
