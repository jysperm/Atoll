import { useEffect, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  ChevronRight,
  CornerDownRight,
  Ellipsis,
  ExternalLink,
  Heart,
  Link2,
  Lock,
  MessageCircle,
  Pencil,
  Repeat2,
  Sparkles,
  ThumbsDown,
  ThumbsUp,
  Trash2,
  Users,
  X,
} from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, fullTime, groupPath, hostOf, itemPath, mediaSrc, personPath, plainText, postPath, shortURL, timeAgo } from '../lib/format'
import type { Media, Post, Ref, Thread } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Composer } from './Composer'
import { Avatar, Confirm, Dialog, Menu, useToast } from './ui'

interface PostCardProps {
  post: Post
  // focus: the post a thread page is about, shown large and in full.
  // nested: inside a card or under another post, without its own border.
  variant?: 'list' | 'focus' | 'nested'
  // Apply the agent's highlight and fold; off in the chronological view.
  curated?: boolean
  // Draw a line down from the avatar to the post below, in a thread.
  connected?: boolean
  // Shown under the post it replies to, so saying what it replies to is noise.
  inThread?: boolean
  // Entries added to the post's menu, and a note shown above it.
  menuItems?: MenuEntry[]
  note?: ReactNode
}

type MenuEntry = { label: string; icon?: ReactNode; onSelect: () => void; danger?: boolean } | false | null | undefined

interface PostViewProps extends PostCardProps {
  // The repost through which this post reached the timeline.
  repost?: Post
}

function isBareRepost(post: Post): Ref | undefined {
  const repostOf = post.refs?.find((r) => r.rel === 'repost')
  return repostOf && !post.content && !post.title && !(post.media?.length ?? 0) ? repostOf : undefined
}

// A repost with nothing added is shown as the original post, so that replies
// and likes go to what was actually written.
export function PostCard(props: PostCardProps) {
  const viewer = useViewer()
  const repostOf = isBareRepost(props.post)
  if (repostOf && viewer.owner && !props.post.deleted) return <RepostCard {...props} url={repostOf.url} />
  return <PostView {...props} />
}

function RepostCard({ url, ...props }: PostCardProps & { url: string }) {
  const original = useQuery({
    queryKey: ['thread', url],
    queryFn: () => call<Thread>('post_get', { id: url }),
    retry: false,
    staleTime: 5 * 60_000,
  })
  if (original.isLoading) {
    return <div className={cx('h-24', props.variant !== 'nested' && 'border-b border-line')} aria-busy />
  }
  const post = original.data?.post
  if (!post || post.deleted) return <PostView {...props} />
  return <PostView {...props} post={{ ...post, annotation: props.post.annotation }} repost={props.post} />
}

// Long posts are cut short in lists, with a link to the whole thing.
const longText = 900

function PostView({ post, variant = 'list', curated = false, connected, inThread, menuItems, note, repost }: PostViewProps) {
  const viewer = useViewer()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const [replying, setReplying] = useState(false)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [unfolded, setUnfolded] = useState(false)

  const focus = variant === 'focus'
  const path = postPath(post, viewer.baseURL)
  const annotation = curated ? post.annotation : undefined
  const refs = post.refs ?? []
  const replyTo = inThread ? undefined : refs.find((r) => r.rel === 'reply')
  const repostOf = refs.find((r) => r.rel === 'repost')
  const quoteOf = refs.find((r) => r.rel === 'quote')
  const bare = !!isBareRepost(post)
  const reposter = repost ?? (bare ? post : undefined)
  const authorLink = post.mine ? '/' : viewer.owner ? personPath(post.author.domain) : `${location.protocol}//${post.author.domain}/`

  if (post.deleted) {
    return (
      <div className={cx('px-4 py-3 text-sm text-muted', variant === 'list' && 'border-b border-line')}>This post was deleted by its author.</div>
    )
  }

  if (annotation?.emphasis === 'fold' && !unfolded) {
    return (
      <button
        type="button"
        onClick={() => setUnfolded(true)}
        className={cx(
          'flex w-full items-center gap-2.5 px-4 py-2.5 text-left text-[13px] text-muted transition-colors hover:bg-sunken',
          variant === 'list' && 'border-b border-line',
        )}
      >
        <ChevronRight className="size-4 shrink-0" />
        <Avatar person={post.author} size={20} />
        <span className="shrink-0 font-medium text-soft">{displayName(post.author)}</span>
        <span className="min-w-0 flex-1 truncate">{post.title || plainText(post)}</span>
        {annotation.reason && <span className="hidden max-w-[40%] shrink-0 truncate italic sm:block">{annotation.reason}</span>}
      </button>
    )
  }

  const openThread = (event: React.MouseEvent) => {
    if (focus) return
    // A click on the post opens it, unless it was on something of its own
    // or the reader is selecting text.
    if ((event.target as HTMLElement).closest('a, button, video, audio, input, textarea, [role="dialog"], [data-stop]')) return
    if (window.getSelection()?.toString()) return
    if (!viewer.owner && !post.mine) return
    navigate(path)
  }

  const truncated = !focus && (post.content.length > longText || post.type === 'article')
  const highlighted = annotation?.emphasis === 'highlight'

  const menu = (
    <Menu
      label="More"
      items={[
        {
          label: 'Copy link',
          icon: <Link2 />,
          onSelect: async () => {
            await navigator.clipboard?.writeText(post.url || post.id)
            toast('Link copied')
          },
        },
        !post.mine && { label: `Open on ${hostOf(post.url || post.id)}`, icon: <ExternalLink />, onSelect: () => window.open(post.url || post.id, '_blank', 'noopener') },
        viewer.owner &&
          !post.mine && {
            label: 'More like this',
            icon: <ThumbsUp />,
            onSelect: () => feedback('more'),
          },
        viewer.owner &&
          !post.mine && {
            label: 'Less like this',
            icon: <ThumbsDown />,
            onSelect: () => feedback('less'),
          },
        ...(menuItems ?? []),
        viewer.owner && post.mine && { label: 'Edit', icon: <Pencil />, onSelect: () => setEditing(true) },
        viewer.owner && post.mine && { label: 'Delete', icon: <Trash2 />, danger: true, onSelect: () => setDeleting(true) },
      ]}
    >
      <Ellipsis className="size-4.5" />
    </Menu>
  )

  async function feedback(kind: 'more' | 'less') {
    try {
      await call('curation_feedback_add', { id: post.id, kind })
      toast(kind === 'more' ? 'Noted: more like this' : 'Noted: less like this')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  return (
    <article
      onClick={openThread}
      className={cx(
        'relative px-4 transition-colors',
        variant === 'list' && 'border-b border-line',
        focus ? 'pt-4 pb-1' : 'py-3.5',
        !focus && (viewer.owner || post.mine) && 'cursor-pointer hover:bg-sunken/50',
        highlighted && 'bg-accent-soft/40',
      )}
    >
      {highlighted && <span className="absolute inset-y-0 left-0 w-0.75 bg-accent" aria-hidden />}
      {note && <div className="mb-2 flex flex-wrap items-center gap-2 pl-13">{note}</div>}

      {(highlighted || reposter || (post.group && variant !== 'nested')) && (
        <div className="mb-1.5 flex flex-wrap items-center gap-x-3 gap-y-0.5 pl-13 text-[13px] text-muted">
          {highlighted && (
            <span className="inline-flex items-center gap-1 font-medium text-accent">
              <Sparkles className="size-3.5" />
              {annotation?.reason || 'Highlighted for you'}
            </span>
          )}
          {reposter && (
            <span className="inline-flex items-center gap-1">
              <Repeat2 className="size-3.5" />
              {reposter.mine ? 'You reposted' : `${displayName(reposter.author)} reposted`}
            </span>
          )}
          {post.group && variant !== 'nested' && (
            <Link to={viewer.owner ? groupPath(post.group.url, viewer.baseURL) : post.group.url} className="inline-flex items-center gap-1 hover:text-ink">
              <Users className="size-3.5" />
              {post.group.name || hostOf(post.group.url)}
            </Link>
          )}
        </div>
      )}

      <div className={cx('flex gap-3', focus && 'items-center')}>
        <div className="flex flex-col items-center">
          <Link to={authorLink} aria-label={displayName(post.author)}>
            <Avatar person={post.author} size={focus ? 44 : 40} />
          </Link>
          {connected && <span className="mt-1.5 w-0.5 flex-1 rounded-full bg-line" aria-hidden />}
        </div>

        <div className="min-w-0 flex-1">
          <div className="flex items-start gap-2">
            <div className={cx('min-w-0 flex-1', focus ? 'leading-tight' : 'flex flex-wrap items-baseline gap-x-1.5')}>
              <Link to={authorLink} className="truncate font-semibold hover:underline">
                {displayName(post.author)}
              </Link>
              <span className={cx('truncate text-muted', focus ? 'block text-sm' : 'text-[14px]')}>@{post.author.domain}</span>
              {!focus && (
                <>
                  <span className="text-muted" aria-hidden>
                    ·
                  </span>
                  <Link to={viewer.owner || post.mine ? path : post.url} title={fullTime(post.published_at)} className="shrink-0 text-[14px] text-muted hover:underline">
                    <time dateTime={post.published_at}>{timeAgo(post.published_at)}</time>
                  </Link>
                  {post.visibility === 'restricted' && <Lock className="size-3.5 shrink-0 self-center text-muted" aria-label="Not public" />}
                </>
              )}
            </div>
            <div className="-mt-1 -mr-2" data-stop>
              {menu}
            </div>
          </div>

          {!focus && <Body post={post} truncated={truncated} path={path} replyTo={replyTo} quoteOf={quoteOf} repostOf={repostOf} bare={bare} />}
        </div>
      </div>

      {focus && (
        <div className="mt-3">
          <Body post={post} truncated={false} path={path} replyTo={replyTo} quoteOf={quoteOf} repostOf={repostOf} bare={bare} focus />
          <div className="mt-3 flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted">
            <time dateTime={post.published_at}>{fullTime(post.published_at)}</time>
            {post.modified_at && post.modified_at !== post.published_at && <span title={fullTime(post.modified_at)}>· edited</span>}
            <span>·</span>
            <AudienceNote post={post} />
          </div>
        </div>
      )}

      {annotation?.tags && annotation.tags.length > 0 && (
        <div className={cx('mt-2 flex flex-wrap gap-1.5', !focus && 'pl-13')}>
          {annotation.tags.map((tag) => (
            <span key={tag} className="rounded-full bg-sunken px-2 py-0.5 text-xs text-soft">
              {tag}
            </span>
          ))}
        </div>
      )}

      <div className={cx(!focus && 'pl-13', focus && 'mt-2 border-y border-line py-1')} data-stop>
        <Actions post={post} focus={focus} onReply={() => setReplying((v) => !v)} />
      </div>

      {replying && viewer.owner && (
        <div className={cx(!focus && 'pl-13')} data-stop>
          <Composer
            replyTo={post}
            compact
            autoFocus
            onCancel={() => setReplying(false)}
            onDone={() => {
              setReplying(false)
              toast('Reply posted')
            }}
          />
        </div>
      )}

      <Dialog open={editing} onClose={() => setEditing(false)} title="Edit post" wide>
        <Composer edit={post} compact autoFocus onCancel={() => setEditing(false)} onDone={() => setEditing(false)} />
      </Dialog>
      <Confirm
        open={deleting}
        onClose={() => setDeleting(false)}
        title="Delete this post?"
        action="Delete"
        onConfirm={async () => {
          await call('post_delete', { id: post.id })
          await refresh()
          toast('Post deleted')
          if (focus) navigate(viewer.owner ? '/home' : '/')
        }}
      >
        Its content is erased here, and everyone who received it is told it is gone. Copies other people already keep cannot be recalled.
      </Confirm>
    </article>
  )
}

function AudienceNote({ post }: { post: Post }) {
  if (post.group) {
    return (
      <span className="inline-flex items-center gap-1">
        <Users className="size-3.5" /> In {post.group.name || 'a group'}
      </span>
    )
  }
  if (post.visibility === 'public') return <span>Public</span>
  const audience = post.audience
  let text = 'Not public'
  if (audience?.kind === 'following') text = 'Only people you follow'
  if (audience?.kind === 'direct') text = `Only ${(audience.to ?? []).join(', ')}`
  if (audience?.kind === 'group') text = 'Only a group’s members'
  return (
    <span className="inline-flex items-center gap-1">
      <Lock className="size-3.5" /> {text}
    </span>
  )
}

interface BodyProps {
  post: Post
  truncated: boolean
  path: string
  replyTo?: Ref
  quoteOf?: Ref
  repostOf?: Ref
  bare: boolean
  focus?: boolean
}

function Body({ post, truncated, path, replyTo, quoteOf, repostOf, bare, focus }: BodyProps) {
  const viewer = useViewer()
  const canOpen = viewer.owner || post.mine
  return (
    <>
      {replyTo && (
        <div className="mt-0.5 flex items-center gap-1 text-[13px] text-muted">
          <CornerDownRight className="size-3.5" />
          Replying to{' '}
          {viewer.owner ? (
            <Link to={itemPath(replyTo.url, viewer.baseURL)} className="text-accent hover:underline">
              {hostOf(replyTo.url)}
            </Link>
          ) : (
            <a href={replyTo.url} className="text-accent hover:underline">
              {hostOf(replyTo.url)}
            </a>
          )}
        </div>
      )}
      {post.title && (
        <h2 className={cx('font-semibold', focus ? 'mb-2 font-serif text-[26px] leading-tight tracking-tight' : 'mt-1 text-[17px] leading-snug')}>{post.title}</h2>
      )}
      {post.type === 'article' && truncated ? (
        // An article is introduced by its opening lines; the piece itself is read on its own page.
        <p className="mt-1 line-clamp-3 text-soft">{plainText(post)}</p>
      ) : (
        (post.html || post.content) && (
          <div className={cx(truncated && 'max-h-56 overflow-hidden [mask-image:linear-gradient(to_bottom,black_65%,transparent)]')}>
            {post.html ? (
              <div
                className={cx('content mt-1', focus && (post.type === 'article' ? 'article' : 'text-[17px] leading-relaxed'))}
                dangerouslySetInnerHTML={{ __html: post.html }}
              />
            ) : (
              <div className="content mt-1 whitespace-pre-wrap">{post.content}</div>
            )}
          </div>
        )
      )}
      {truncated &&
        (canOpen ? (
          <Link to={path} className="mt-1 inline-block text-sm font-medium text-accent hover:underline">
            Read more
          </Link>
        ) : (
          <a href={post.url} className="mt-1 inline-block text-sm font-medium text-accent hover:underline">
            Read more
          </a>
        ))}
      {post.media && post.media.length > 0 && <MediaGrid post={post} />}
      {(quoteOf || (bare && repostOf)) && <Embedded url={(quoteOf ?? repostOf)!.url} />}
      {!bare && repostOf && !quoteOf && <Embedded url={repostOf.url} />}
    </>
  )
}

// --- Actions ---

function Actions({ post, focus, onReply }: { post: Post; focus: boolean; onReply: () => void }) {
  const viewer = useViewer()
  const toast = useToast()
  const [liked, setLiked] = useState(!!post.liked)
  const [reposted, setReposted] = useState(!!post.reposted)
  useEffect(() => setLiked(!!post.liked), [post.liked])
  useEffect(() => setReposted(!!post.reposted), [post.reposted])

  const counts = post.counts ?? { replies: 0, likes: 0, reposts: 0 }
  // On other people's posts the instance knows only part of what others did.
  const approx = !post.mine
  // The counts include the owner's own like; follow the button without waiting for a reload.
  const likes = counts.likes + (liked ? 1 : 0) - (post.liked ? 1 : 0)
  const reposts = counts.reposts + (reposted ? 1 : 0) - (post.reposted ? 1 : 0)

  const react = async (rel: 'like' | 'repost', on: boolean, set: (v: boolean) => void) => {
    set(on)
    try {
      await call('react', { rel, url: post.id, on })
    } catch (err) {
      set(!on)
      toast(errorMessage(err))
    }
  }

  if (!viewer.owner) {
    if (!counts.replies && !likes && !reposts) return <div className="h-1" />
    return (
      <div className="mt-2 flex gap-5 text-[13px] text-muted">
        {counts.replies > 0 && <Stat icon={<MessageCircle className="size-4" />} n={counts.replies} />}
        {reposts > 0 && <Stat icon={<Repeat2 className="size-4" />} n={reposts} />}
        {likes > 0 && <Stat icon={<Heart className="size-4" />} n={likes} />}
      </div>
    )
  }

  return (
    <div className={cx('-ml-2 flex items-center gap-1', focus ? 'justify-around' : 'mt-1.5 max-w-xs justify-between')}>
      <ActionButton label="Reply" count={counts.replies} approx={approx} onClick={onReply} hover="hover:text-accent hover:bg-accent-soft">
        <MessageCircle className="size-[18px]" />
      </ActionButton>
      <ActionButton
        label={reposted ? 'Undo repost' : 'Repost'}
        count={reposts}
        approx={approx}
        active={reposted}
        activeClass="text-repost"
        hover="hover:text-repost hover:bg-repost/10"
        onClick={() => react('repost', !reposted, setReposted)}
      >
        <Repeat2 className="size-[18px]" />
      </ActionButton>
      <ActionButton
        label={liked ? 'Unlike' : 'Like'}
        count={likes}
        approx={approx}
        active={liked}
        activeClass="text-like"
        hover="hover:text-like hover:bg-like/10"
        onClick={() => react('like', !liked, setLiked)}
      >
        <Heart className={cx('size-[18px]', liked && 'fill-current')} />
      </ActionButton>
    </div>
  )
}

function Stat({ icon, n }: { icon: ReactNode; n: number }) {
  return (
    <span className="inline-flex items-center gap-1.5">
      {icon}
      {n}
    </span>
  )
}

function ActionButton(props: { label: string; count: number; approx?: boolean; active?: boolean; activeClass?: string; hover: string; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-label={props.label}
      title={props.label}
      aria-pressed={props.active}
      onClick={props.onClick}
      className={cx('group inline-flex h-8 items-center gap-1 rounded-full pr-2.5 pl-2 text-[13px] transition-colors', props.active ? props.activeClass : 'text-muted', props.hover)}
    >
      {props.children}
      <span className="min-w-3 tabular-nums">{props.count > 0 ? `${props.count}${props.approx ? '+' : ''}` : ''}</span>
    </button>
  )
}

// --- Media ---

function MediaGrid({ post }: { post: Post }) {
  const viewer = useViewer()
  const [open, setOpen] = useState<number | null>(null)
  const media = post.media ?? []
  const src = (m: Media) => mediaSrc(post, m, viewer.owner)
  const images = media.filter((m) => m.mime.startsWith('image/'))
  const others = media.filter((m) => !m.mime.startsWith('image/'))
  const shown = images.slice(0, 4)

  return (
    <div className="mt-2.5 space-y-2" data-stop>
      {images.length === 1 && (
        <button type="button" onClick={() => setOpen(0)} className="block overflow-hidden rounded-2xl border border-line bg-sunken">
          <img
            src={src(images[0])}
            alt={images[0].alt ?? ''}
            loading="lazy"
            width={images[0].width}
            height={images[0].height}
            className="max-h-[520px] w-auto max-w-full object-contain"
          />
        </button>
      )}
      {images.length > 1 && (
        <div className="grid grid-cols-2 gap-0.5 overflow-hidden rounded-2xl border border-line">
          {shown.map((m, i) => (
            <button
              type="button"
              key={m.url}
              onClick={() => setOpen(i)}
              className={cx('relative bg-sunken', shown.length === 3 && i === 0 ? 'row-span-2 aspect-auto' : 'aspect-[4/3]')}
            >
              <img src={src(m)} alt={m.alt ?? ''} loading="lazy" className="absolute inset-0 size-full object-cover" />
              {i === 3 && images.length > 4 && (
                <span className="absolute inset-0 flex items-center justify-center bg-black/55 text-xl font-semibold text-white">+{images.length - 4}</span>
              )}
            </button>
          ))}
        </div>
      )}
      {others.map((m) =>
        m.mime.startsWith('video/') ? (
          <video key={m.url} src={src(m)} controls preload="metadata" className="max-h-[520px] w-full rounded-2xl border border-line bg-black" />
        ) : (
          <audio key={m.url} src={src(m)} controls preload="metadata" className="w-full" />
        ),
      )}
      {open !== null && <Lightbox images={images.map((m) => ({ src: src(m), alt: m.alt ?? '' }))} start={open} onClose={() => setOpen(null)} />}
    </div>
  )
}

function Lightbox({ images, start, onClose }: { images: { src: string; alt: string }[]; start: number; onClose: () => void }) {
  const [index, setIndex] = useState(start)
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
      if (event.key === 'ArrowRight') setIndex((i) => Math.min(images.length - 1, i + 1))
      if (event.key === 'ArrowLeft') setIndex((i) => Math.max(0, i - 1))
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [images.length, onClose])
  const image = images[index]
  return createPortal(
    <div className="animate-fade fixed inset-0 z-50 flex flex-col bg-black/92" onClick={onClose} role="dialog" aria-label="Image">
      <button type="button" aria-label="Close" className="absolute top-4 right-4 z-10 flex size-10 items-center justify-center rounded-full bg-white/10 text-white hover:bg-white/20">
        <X className="size-5" />
      </button>
      <div className="flex min-h-0 flex-1 items-center justify-center p-4">
        <img src={image.src} alt={image.alt} className="max-h-full max-w-full object-contain" onClick={(event) => event.stopPropagation()} />
      </div>
      {(image.alt || images.length > 1) && (
        <div className="px-6 pb-6 text-center text-sm text-white/80" onClick={(event) => event.stopPropagation()}>
          {image.alt}
          {images.length > 1 && (
            <div className="mt-2 flex justify-center gap-1.5">
              {images.map((_, i) => (
                <button
                  key={i}
                  type="button"
                  aria-label={`Image ${i + 1}`}
                  onClick={() => setIndex(i)}
                  className={cx('size-2 rounded-full', i === index ? 'bg-white' : 'bg-white/35')}
                />
              ))}
            </div>
          )}
        </div>
      )}
    </div>,
    document.body,
  )
}

// --- A post shown inside another: what was quoted or reposted ---

function Embedded({ url }: { url: string }) {
  const viewer = useViewer()
  const thread = useQuery({
    queryKey: ['thread', url],
    queryFn: () => call<Thread>('post_get', { id: url }),
    enabled: viewer.owner,
    retry: false,
    staleTime: 5 * 60_000,
  })
  const post = thread.data?.post

  if (!post || post.deleted) {
    return (
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        data-stop
        className="mt-2.5 flex items-center gap-2 rounded-2xl border border-line px-3.5 py-2.5 text-sm text-soft transition-colors hover:bg-sunken"
      >
        <ExternalLink className="size-4 shrink-0 text-muted" />
        <span className="truncate">{post?.deleted ? 'This post was deleted' : shortURL(url)}</span>
      </a>
    )
  }
  const image = post.media?.find((m) => m.mime.startsWith('image/'))
  const text = plainText(post)
  return (
    <Link
      to={postPath(post, viewer.baseURL)}
      data-stop
      className="mt-2.5 block overflow-hidden rounded-2xl border border-line transition-colors hover:bg-sunken/60"
    >
      <div className="px-3.5 py-2.5">
        <div className="flex items-center gap-2 text-[14px]">
          <Avatar person={post.author} size={20} />
          <span className="truncate font-semibold">{displayName(post.author)}</span>
          <span className="truncate text-muted">@{post.author.domain}</span>
          <span className="shrink-0 text-muted">· {timeAgo(post.published_at)}</span>
        </div>
        {post.title && <div className="mt-1 font-semibold">{post.title}</div>}
        {text && <div className="mt-1 line-clamp-6 text-[14.5px] text-soft">{text}</div>}
      </div>
      {image && <img src={mediaSrc(post, image, viewer.owner)} alt={image.alt ?? ''} loading="lazy" className="max-h-72 w-full border-t border-line object-cover" />}
    </Link>
  )
}
