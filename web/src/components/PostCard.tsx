import { useEffect, useRef, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { Link } from 'react-router-dom'
import { Bot, BotOff, ChevronRight, CornerDownRight, Ellipsis, ExternalLink, GalleryHorizontalEnd, Languages, Link2, Lock, MapPin, MessageCircle, MessageSquareText, Pencil, Sparkle, ThumbsDown, ThumbsUp, Trash2, Users } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, fullTime, groupName, groupPath, hostOf, names, placeName, plainText, previewText, timeAgo, translated } from '../lib/format'
import { languageName } from '../lib/details'
import { feedbackText, presetOf, withPreset, type Preset } from '../lib/feedback'
import { t } from '../lib/i18n'
import { PostLink, useContentLinks, useOpenPost, useSidePost } from '../lib/side'
import type { Post, PostLocation } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { AddToCollection } from './Collections'
import { Composer } from './Composer'
import { MediaGrid } from './Media'
import { DomainBesideName, PersonAnchor } from './PersonAnchor'
import { QuoteList } from './QuoteCard'
import { Reactions } from './Reactions'
import { UpdateLink } from './Update'
import { Avatar, Button, Confirm, Dialog, ErrorNote, Menu, Popover, Textarea, useToast } from './ui'
import { Veil } from './Veil'

type MenuEntry = { label: string; icon?: ReactNode; onSelect: () => void; danger?: boolean } | false | null | undefined

// list: in a timeline. small: under another post in a timeline, without
// actions of its own. reply, nested: the two levels of replies on a post's page.
type Size = 'list' | 'small' | 'reply' | 'nested'

const avatarSize: Record<Size, number> = { list: 40, small: 28, reply: 36, nested: 28 }

interface RowProps {
  post: Post
  size?: Size
  // Draw a line from the avatar down to the next post.
  connected?: boolean
  // What the post replies to is right above it, so saying so is noise.
  underParent?: boolean
  // Omit the quote card pointing to this URL (already shown above in a thread).
  omitQuoteURL?: string
  // Lines above the author's name.
  above?: ReactNode
  badge?: ReactNode
  menuItems?: MenuEntry[]
  className?: string
}

// PostCard is an entry of a list: a post, what it replies to above it, and a
// few replies below it.
// note: a line of the list's own above the post.
export function PostCard({ post, curated = false, boxed = false, note }: { post: Post; curated?: boolean; boxed?: boolean; note?: ReactNode }) {
  const viewer = useViewer()
  const { url: openURL } = useSidePost()
  const [unfolded, setUnfolded] = useState(false)
  const annotation = curated ? post.annotation : undefined
  const parent = post.reply_to
  const below = [...(parent ? [post] : []), ...(post.top_replies ?? [])]
  const lead = parent ?? post
  const chosen = new Set(curated ? (post.annotation?.replies ?? []) : [])
  const selected = !!openURL && (openURL === lead.url || below.some((p) => p.url === openURL))
  const frame = cx(!boxed && 'border-b border-line', selected ? 'bg-sunken' : 'bg-surface')

  if (annotation?.emphasis === 'fold' && !unfolded) {
    return (
      <button
        type="button"
        onClick={() => setUnfolded(true)}
        className={cx('flex w-full items-center gap-2.5 px-4 py-2.5 text-left text-[13px] text-muted transition-colors hover:bg-sunken', frame)}
      >
        <ChevronRight className="size-4 shrink-0" />
        <Avatar person={post.author} size={20} />
        <span className="shrink-0 font-medium text-soft">{displayName(post.author)}</span>
        <span className="min-w-0 flex-1 truncate">{previewText(post)}</span>
        {annotation.reason && <span className="hidden max-w-[40%] shrink-0 truncate italic sm:block">{annotation.reason}</span>}
      </button>
    )
  }

  const above = (
    <>
      {note}
      {annotation?.emphasis === 'highlight' && (
        <span className="flex items-start gap-1.5 font-medium text-accent">
          <Sparkle className="mt-[3px] size-3.5 shrink-0" />
          {annotation.reason || t.post.highlighted}
        </span>
      )}
      {!!post.reacted_by?.length && (
        <span className="flex items-start gap-1.5">
          <span className="shrink-0 leading-[18px]">{[...new Set(post.reacted_by.map((r) => r.emoji))].slice(0, 3).join('')}</span>
          {t.post.reacted(names(post.reacted_by.map((r) => r.person)))}
        </span>
      )}
      {parent && (
        <span className="flex items-center gap-1.5">
          <MessageCircle className="size-3.5 shrink-0" />
          {t.post.replied(post.mine && viewer.owner ? undefined : displayName(post.author))}
        </span>
      )}
      <GroupNote post={post} />
    </>
  )

  return (
    <article className={cx('px-4 py-3.5 transition-colors', frame)}>
      <PostRow post={lead} above={above} connected={below.length > 0} />
      {below.map((reply, i) => (
        <PostRow
          key={reply.url}
          post={reply}
          size="small"
          connected={i < below.length - 1}
          underParent={[lead, ...below.slice(0, i)].some((p) => p.url === replyTarget(reply))}
          badge={chosen.has(reply.url) && <Sparkle className="size-3.5 shrink-0 text-accent" aria-label={t.post.chosenByAgent} />}
        />
      ))}
    </article>
  )
}

function replyTarget(post: Post): string | undefined {
  return post.refs?.find((r) => r.rel === 'reply')?.url
}

function GroupNote({ post }: { post: Post }) {
  const viewer = useViewer()
  if (!post.group) return null
  return (
    <Link to={viewer.owner ? groupPath(post.group.url, viewer.baseURL) : post.group.url} className="flex items-center gap-1.5 hover:text-ink">
      <Users className="size-3.5 shrink-0" />
      <span className="truncate">{groupName(post.group)}</span>
    </Link>
  )
}

// Long posts are cut short in lists, with a link to the whole thing.
const longText = 900

export function PostRow({ post, size = 'list', connected, underParent, omitQuoteURL, above, badge, menuItems, className }: RowProps) {
  const viewer = useViewer()
  const open = useOpenPost()
  const toast = useToast()
  const [replying, setReplying] = useState(false)
  const [shown, agentLines] = useAgentWork(post)
  // Visitors read other people's posts on the author's own site.
  const here = viewer.owner || post.mine

  if (post.deleted) {
    return <div className={cx('py-3 text-sm text-muted', className)}>{t.post.deleted}</div>
  }

  const onClick = (event: React.MouseEvent) => {
    if (!here) return
    // A click on the post opens it, unless it was on something of its own
    // or the reader is selecting text.
    if ((event.target as HTMLElement).closest('a, button, video, audio, input, textarea, [role="dialog"], [data-stop]')) return
    if (window.getSelection()?.toString()) return
    open(post.url)
  }
  const time = (
    <time dateTime={post.published_at} title={fullTime(post.published_at)}>
      {timeAgo(post.published_at)}
    </time>
  )

  return (
    <div onClick={onClick} className={cx(here && 'cursor-pointer', className)}>
      {/* On its own, so that the avatar stays level with the name. */}
      {above && <div className="mb-1.5 space-y-0.5 text-[13px] leading-[19px] text-muted empty:hidden">{above}</div>}
      <div className="flex gap-3">
        <div className={cx('flex shrink-0 flex-col items-center', size === 'small' && 'w-10')}>
          <PersonAnchor person={post.author} label={displayName(post.author)} className="flex">
            <Avatar person={post.author} size={avatarSize[size]} />
          </PersonAnchor>
          {connected && <span className={cx('mt-1.5 w-0.5 flex-1 bg-line', size !== 'reply' && 'mb-1.5 rounded-full')} aria-hidden />}
        </div>

        <div className={cx('min-w-0 flex-1', connected && 'pb-3')}>
          <div className="flex items-start gap-2">
            <div className="flex min-w-0 flex-1 items-center gap-x-1.5 leading-[22px]">
              <PersonAnchor person={post.author} className="truncate font-semibold hover:underline">
                {displayName(post.author)}
              </PersonAnchor>
              {size === 'list' && <DomainBesideName domain={post.author.domain} />}
              <span className="shrink-0 text-[14px] text-muted">
                {size === 'list' && '· '}
                {here ? (
                  <PostLink url={post.url} className="hover:underline">
                    {time}
                  </PostLink>
                ) : (
                  <a href={post.url} className="hover:underline">
                    {time}
                  </a>
                )}
              </span>
              {post.visibility === 'restricted' && !post.group && <Lock className="size-3.5 shrink-0 text-muted" aria-label={t.common.notPublic} />}
              <AssistedMark post={post} />
              <PeopleOnlyMark post={post} />
              {badge}
            </div>
            {size !== 'small' && (
              <div className="-my-1.5 -mr-2" data-stop>
                <PostMenu post={post} extra={menuItems} />
              </div>
            )}
          </div>
          <div className="mt-0.5 mb-1 space-y-0.5 text-[13px] leading-[19px] text-muted empty:hidden">{agentLines}</div>
          <Body post={shown} underParent={underParent} omitQuoteURL={omitQuoteURL} />
          {size !== 'small' && (
            <div data-stop>
              <PostActions post={post} onReply={() => setReplying((v) => !v)} className="mt-1" />
              {replying && (
                <div className="mt-2 border-t border-line">
                  <Composer
                    replyTo={post}
                    compact
                    autoFocus
                    onCancel={() => setReplying(false)}
                    onDone={(created) => {
                      setReplying(false)
                      const isReply = created.refs?.some((r) => r.rel === 'reply')
                      toast(isReply ? t.post.replyPosted : t.post.quotePosted)
                    }}
                  />
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

// FocusPost is the post a page is about, in full.
export function FocusPost({ post, onReply, menuItems, onDeleted }: { post: Post; onReply: () => void; menuItems?: MenuEntry[]; onDeleted: () => void }) {
  const [shown, agentLines] = useAgentWork(post, true)
  if (post.deleted) {
    return <div className="border-b border-line px-4 py-6 text-sm text-muted">{t.post.deleted}</div>
  }
  return (
    <article className="border-b border-line px-4 pt-4 pb-2.5">
      <div className="mb-1 text-[13px] text-muted empty:hidden">
        <GroupNote post={post} />
      </div>
      <div className="flex items-center gap-3">
        <PersonAnchor person={post.author} label={displayName(post.author)} className="flex">
          <Avatar person={post.author} size={44} />
        </PersonAnchor>
        <div className="min-w-0 flex-1 leading-[21px]">
          <PersonAnchor person={post.author} className="block truncate font-semibold hover:underline">
            {displayName(post.author)}
          </PersonAnchor>
          <div className="flex flex-wrap items-center gap-x-1.5 text-sm text-muted">
            <span className="truncate">@{post.author.domain}</span>
            <time dateTime={post.published_at} title={fullTime(post.published_at)}>
              · {timeAgo(post.published_at)}
            </time>
            {post.modified_at && post.modified_at !== post.published_at && <span title={fullTime(post.modified_at)}>· {t.post.edited}</span>}
            <AudienceNote post={post} />
            <AssistedMark post={post} />
            <PeopleOnlyMark post={post} />
          </div>
        </div>
        <div className="-mr-2 self-start">
          <PostMenu post={post} extra={menuItems} onDeleted={onDeleted} />
        </div>
      </div>
      <div className="mt-3">
        <div className="mb-2 space-y-1 text-[13px] leading-[19px] text-muted empty:hidden">{agentLines}</div>
        <Body post={shown} underParent focus />
      </div>
      <PostActions post={post} onReply={onReply} focus className="mt-2.5" />
    </article>
  )
}

// Only members can reply to what is posted in a group.
export const canReply = (post: Post) => !post.group || !!post.group.member

function PostActions({ post, focus, onReply, className }: { post: Post; focus?: boolean; onReply: () => void; className?: string }) {
  const viewer = useViewer()
  const replies = post.counts?.replies ?? 0
  // Without a count it is a circle; the margins take the width of a digit, so what follows lines up from post to post.
  const shape = cx('inline-flex h-8 items-center rounded-full text-[13px] tabular-nums', replies ? 'min-w-12 gap-1.5 px-2' : 'mr-[15px] ml-px w-8 justify-center')
  if (!viewer.owner && !replies && !post.counts?.reactions?.length) return null
  return (
    <div className={cx('flex flex-wrap items-center gap-x-1.5 gap-y-1', (viewer.owner || replies > 0) && '-ml-2', className)}>
      {viewer.owner && post.group && !canReply(post) ? (
        <Explained
          text={t.post.onlyMembersReply(groupName(post.group))}
          label={`${replies ? t.post.replySoFar(replies) : t.post.reply}. ${t.post.onlyMembersReply(groupName(post.group))}`}
          aria-disabled
          className={cx(shape, 'cursor-default text-muted/50')}
        >
          <MessageCircle className="size-[18px]" />
          {replies || ''}
        </Explained>
      ) : viewer.owner ? (
        <button
          type="button"
          aria-label={replies ? t.post.replySoFar(replies) : t.post.reply}
          title={t.post.reply}
          onClick={onReply}
          className={cx(shape, 'text-muted transition-colors hover:bg-accent-soft hover:text-accent')}
        >
          <MessageCircle className="size-[18px]" />
          {replies || ''}
        </button>
      ) : (
        replies > 0 && (
          <span className="inline-flex h-8 items-center gap-1.5 px-2 text-[13px] text-muted tabular-nums">
            <MessageCircle className="size-[18px]" />
            {replies}
          </span>
        )
      )}
      <Reactions post={post} focus={focus} />
    </div>
  )
}

export function PostMenu({ post, extra, onDeleted }: { post: Post; extra?: MenuEntry[]; onDeleted?: () => void }) {
  const viewer = useViewer()
  const refresh = useRefresh()
  const toast = useToast()
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [collecting, setCollecting] = useState(false)
  const [telling, setTelling] = useState(false)

  const said = presetOf(post.feedback)
  const tell = async (preset: Preset) => {
    try {
      await call('curation_feedback_set', { url: post.url, note: withPreset(preset, post.feedback) })
      await refresh(...withFeedback)
      toast(preset === 'more-like-this' ? t.post.notedMore : t.post.notedLess)
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  return (
    <>
      <Menu
        label={t.common.more}
        items={[
          {
            label: t.post.copyLink,
            icon: <Link2 />,
            onSelect: async () => {
              await navigator.clipboard?.writeText(post.url)
              toast(t.post.linkCopied)
            },
          },
          !post.mine && { label: t.post.openOn(hostOf(post.url)), icon: <ExternalLink />, onSelect: () => window.open(post.url, '_blank', 'noopener') },
          viewer.agentsListen && !post.mine && said !== 'more-like-this' && { label: t.post.moreLikeThis, icon: <ThumbsUp />, onSelect: () => tell('more-like-this') },
          viewer.agentsListen && !post.mine && said !== 'less-like-this' && { label: t.post.lessLikeThis, icon: <ThumbsDown />, onSelect: () => tell('less-like-this') },
          viewer.agentsListen && !post.mine && { label: t.post.tellAgent, icon: <MessageSquareText />, onSelect: () => setTelling(true) },
          ...(extra ?? []),
          viewer.owner && post.mine && { label: t.collections.addTo, icon: <GalleryHorizontalEnd />, onSelect: () => setCollecting(true) },
          viewer.owner && post.mine && { label: t.post.edit, icon: <Pencil />, onSelect: () => setEditing(true) },
          viewer.owner && post.mine && { label: t.post.delete, icon: <Trash2 />, danger: true, onSelect: () => setDeleting(true) },
        ]}
      >
        <Ellipsis className="size-4.5" />
      </Menu>
      {telling && <FeedbackDialog post={post} onClose={() => setTelling(false)} />}
      {collecting && <AddToCollection post={post.url} onClose={() => setCollecting(false)} />}
      <Dialog open={editing} onClose={() => setEditing(false)} title={t.post.editTitle} wide>
        <Composer edit={post} compact autoFocus onCancel={() => setEditing(false)} onDone={() => setEditing(false)} />
      </Dialog>
      <Confirm
        open={deleting}
        onClose={() => setDeleting(false)}
        title={t.post.deleteTitle}
        action={t.post.delete}
        onConfirm={async () => {
          await call('post_delete', { url: post.url })
          await refresh()
          toast(t.post.deletedToast)
          onDeleted?.()
        }}
      >
        {t.post.deleteText}
      </Confirm>
    </>
  )
}

// What is loaded again when the owner has told their agent something.
const withFeedback = ['timeline', 'thread', 'person', 'group']

function FeedbackDialog({ post, onClose }: { post: Post; onClose: () => void }) {
  const refresh = useRefresh()
  const [note, setNote] = useState(post.feedback ?? '')
  const [busy, setBusy] = useState<'save' | 'remove'>()
  const [error, setError] = useState('')
  const run = async (what: 'save' | 'remove') => {
    setBusy(what)
    setError('')
    try {
      await call('curation_feedback_set', { url: post.url, note: what === 'save' ? note : '' })
      await refresh(...withFeedback)
      onClose()
    } catch (err) {
      setError(errorMessage(err))
      setBusy(undefined)
    }
  }
  return (
    <Dialog open onClose={onClose} title={t.post.tellAgentTitle}>
      <Textarea value={note} onChange={(event) => setNote(event.target.value)} rows={3} maxLength={2000} autoFocus placeholder={t.post.tellAgentPlaceholder} aria-label={t.post.tellAgentTitle} />
      <p className="mt-1.5 text-[13px] text-muted">{t.post.tellAgentHint}</p>
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <div className="mt-5 flex justify-end gap-2">
        {post.feedback && (
          <Button variant="danger" className="mr-auto" busy={busy === 'remove'} onClick={() => run('remove')}>
            {t.common.remove}
          </Button>
        )}
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" busy={busy === 'save'} disabled={!note.trim()} onClick={() => run('save')}>
          {t.common.save}
        </Button>
      </div>
    </Dialog>
  )
}

// These lines are lower than a finger needs: they take taps a little beyond themselves.
const easyToTap = "relative before:absolute before:-inset-x-1 before:-inset-y-1 before:content-['']"

// useAgentWork gives the post as the owner reads it at the moment, translated
// or not, and the lines above its text on that and on what they told their agent.
export function useAgentWork(original: Post, whole?: boolean): [Post, ReactNode] {
  const [translate, setTranslate] = useState(() => !untranslated.has(original.url))
  const [editing, setEditing] = useState(false)
  const { agentsListen } = useViewer()
  const translation = original.annotation?.translation
  const lines = (
    <>
      {agentsListen && original.feedback && (
        <button type="button" title={t.post.edit} onClick={() => setEditing(true)} className={cx('flex max-w-full items-start gap-1.5 text-left hover:text-ink', easyToTap)}>
          <Bot className="mt-[3px] size-3.5 shrink-0" aria-hidden />
          <span className={cx('min-w-0 [overflow-wrap:anywhere]', !whole && 'line-clamp-2')}>
            {t.post.youToAgent + t.common.sentenceGap + feedbackText(original.feedback)}
          </span>
        </button>
      )}
      {translation && (
        <span className="flex items-start gap-1.5">
          <Languages className="mt-[3px] size-3.5 shrink-0" aria-hidden />
          <span className="flex min-w-0 flex-wrap gap-x-3 overflow-x-clip">
            <span>{translate ? t.post.translatedFrom(languageName(translation.from)) : t.post.original}</span>
            {/* The dot is cut off at the start of a line. */}
            <span className="relative before:absolute before:-left-2 before:content-['·']">
              <button
                type="button"
                className={cx('font-medium text-soft hover:text-ink hover:underline', easyToTap)}
                onClick={() => {
                  if (translate) untranslated.add(original.url)
                  else untranslated.delete(original.url)
                  setTranslate(!translate)
                }}
              >
                {translate ? t.post.showOriginal : t.post.showTranslation}
              </button>
            </span>
          </span>
        </span>
      )}
      {editing && <FeedbackDialog post={original} onClose={() => setEditing(false)} />}
    </>
  )
  return [translate ? translated(original) : original, lines]
}

const assistedLabel = (post: Post) => (post.assisted_by ? t.assisted.by(post.assisted_by) : t.assisted.label)

// AssistedMark says that a post's author marked it as published with the help
// of AI or automation: an icon beside the lock, since the header line is full
// enough. The name shows on hover, sooner than a title would, or on a tap,
// where there is no hover.
export function AssistedMark({ post }: { post: Post }) {
  if (!post.assisted) return null
  const label = assistedLabel(post)
  return (
    <Explained text={label} label={label} className="inline-flex shrink-0 text-muted hover:text-ink">
      <Bot className="size-3.5" />
    </Explained>
  )
}

// PeopleOnlyMark says that a post's author wants no answers from agents.
function PeopleOnlyMark({ post }: { post: Post }) {
  if (post.agents !== 'none') return null
  return (
    <Explained text={t.ask.none} label={t.ask.none} className="inline-flex shrink-0 text-muted hover:text-ink">
      <BotOff className="size-3.5" />
    </Explained>
  )
}

// Something that does nothing but say what it means, when pointed at or tapped.
function Explained({ text, label, className, children, ...rest }: { text: string; label: string; className: string; children: ReactNode; 'aria-disabled'?: boolean }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [tapped, setTapped] = useState(false)
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])
  const close = () => {
    window.clearTimeout(timer.current)
    setAnchor(null)
    setTapped(false)
  }
  return (
    <button
      type="button"
      aria-label={label}
      {...rest}
      onPointerEnter={(event) => {
        if (event.pointerType !== 'mouse') return
        const el = event.currentTarget
        timer.current = window.setTimeout(() => setAnchor(el), 150)
      }}
      onPointerLeave={(event) => event.pointerType === 'mouse' && !tapped && close()}
      onClick={(event) => {
        if (tapped) return close()
        setAnchor(event.currentTarget)
        setTapped(true)
      }}
      className={className}
    >
      {children}
      {anchor && (
        <Popover anchor={anchor} align="center" onClose={tapped ? close : undefined} className="max-w-64 px-3 py-1.5 text-[13px] text-ink">
          {text}
        </Popover>
      )}
    </button>
  )
}

function AudienceNote({ post }: { post: Post }) {
  if (post.visibility === 'public' || post.group) return null
  const audience = post.audience
  let text = t.common.notPublic
  if (audience?.kind === 'following') text = t.audience.onlyFollowing
  if (audience?.kind === 'direct') text = t.audience.onlyDirect(audience.to ?? [])
  if (audience?.kind === 'group') text = t.audience.onlyGroup
  if (audience?.kind === 'self') text = t.common.onlyYou
  return (
    <span className="inline-flex items-center gap-1">
      · <Lock className="size-3.5" /> {text}
    </span>
  )
}

// Posts with a warning that were opened, which stay open from the timeline to
// the page of the post.
const opened = new Set<string>()
// The same for posts shown in the original instead of the translation.
const untranslated = new Set<string>()

function LocationNote({ location }: { location: PostLocation }) {
  const { latitude, longitude } = location
  const inner = (
    <>
      <MapPin className="size-3.5 shrink-0" />
      <span className="min-w-0 truncate">{placeName(location)}</span>
    </>
  )
  const frame = 'inline-flex max-w-full items-center gap-1 text-[13px] text-muted'
  return (
    <div className="mt-1.5 flex">
      {latitude !== undefined && longitude !== undefined ? (
        <a
          href={`https://www.openstreetmap.org/?mlat=${latitude}&mlon=${longitude}#map=15/${latitude}/${longitude}`}
          target="_blank"
          rel="noopener noreferrer"
          className={cx(frame, 'hover:text-ink hover:underline')}
        >
          {inner}
        </a>
      ) : (
        <span className={frame}>{inner}</span>
      )}
    </div>
  )
}

// Whose agent a post asks that mentions nobody in its text.
function askedPerson(post: Post): string | undefined {
  if (post.agents !== 'ask' || post.html?.includes('data-atoll="person"')) return undefined
  const mention = post.refs?.find((r) => r.rel === 'mention')?.url
  const target = replyTarget(post) ?? mention
  return target && hostOf(hostOf(target) === post.author.domain && mention ? mention : target)
}

// whole: all of it, in the size of lists.
export function Body({ post, underParent, omitQuoteURL, focus, whole }: { post: Post; underParent?: boolean; omitQuoteURL?: string; focus?: boolean; whole?: boolean }) {
  const viewer = useViewer()
  const onContentClick = useContentLinks()
  const replyTo = underParent ? undefined : replyTarget(post)
  const allQuotes = post.quotes ?? post.refs?.filter((r) => r.rel === 'quote').map((r) => ({ url: r.url })) ?? []
  const quotes = omitQuoteURL ? allQuotes.filter((q) => q.url !== omitQuoteURL) : allQuotes
  const [open, setOpen] = useState(() => opened.has(post.url))
  // The button that opened it is gone, and with it the place of the keyboard.
  const shown = useRef<HTMLDivElement>(null)
  const article = post.type === 'article'
  const truncated = !focus && !whole && (post.content.length > longText || article)
  const more = 'mt-1 inline-block text-sm font-medium text-accent hover:underline'
  const asked = askedPerson(post)
  const html = post.agents === 'ask' ? post.html?.replace(/(<a [^>]*data-atoll="person"[^>]*>)@/g, '$1<span class="at">@</span>') : post.html
  const content = (
    <>
      {article && truncated ? (
        // An article is introduced by its opening lines; the piece itself is read on its own page.
        <p className="mt-0.5 line-clamp-3">{plainText(post)}</p>
      ) : (
        (post.html || post.content) && (
          <div className={cx(post.agents === 'ask' && 'asks-agent', truncated && 'max-h-56 overflow-hidden [mask-image:linear-gradient(to_bottom,black_65%,transparent)]')}>
            {asked && <span className={cx('asked-agent', focus && !article && 'text-[17px] leading-relaxed')}><span className="at">@</span>{asked}</span>}
            {html ? (
              <div
                className={cx('content', focus && (article ? 'article' : 'text-[17px] leading-relaxed'))}
                onClick={onContentClick}
                dangerouslySetInnerHTML={{ __html: html }}
              />
            ) : (
              <div className="content whitespace-pre-wrap">{post.content}</div>
            )}
          </div>
        )
      )}
      {truncated &&
        (viewer.owner || post.mine ? (
          <PostLink url={post.url} className={more}>
            {t.post.readMore}
          </PostLink>
        ) : (
          <a href={post.url} className={more}>
            {t.post.readMore}
          </a>
        ))}
      {post.media && post.media.length > 0 && <MediaGrid post={post} />}
      {quotes.length > 0 && <QuoteList quotes={quotes} />}
    </>
  )
  return (
    <>
      {replyTo && (
        <div className="flex items-center gap-1 text-[13px] text-muted">
          <CornerDownRight className="size-3.5" />
          <span>
            {t.post.replyingTo(
              viewer.owner ? (
                <PostLink url={replyTo} className="text-accent hover:underline">
                  {hostOf(replyTo)}
                </PostLink>
              ) : (
                <a href={replyTo} className="text-accent hover:underline">
                  {hostOf(replyTo)}
                </a>
              ),
            )}
          </span>
        </div>
      )}
      {post.title && (
        <h2 className={cx('font-semibold', focus ? 'mb-2 font-serif text-[26px] leading-tight tracking-tight' : 'text-[17px] leading-snug')}>{post.title}</h2>
      )}
      {post.warning && !open ? (
        <Veil
          warning={post.warning}
          className="mt-1"
          onOpen={() => {
            opened.add(post.url)
            flushSync(() => setOpen(true))
            shown.current?.focus({ preventScroll: true })
          }}
        >
          {content}
        </Veil>
      ) : post.warning ? (
        <div ref={shown} tabIndex={-1} className="outline-none">
          {content}
        </div>
      ) : (
        content
      )}
      {post.location && <LocationNote location={post.location} />}
      {post.unsupported && (
        <div className="mt-2 rounded-xl bg-sunken px-3 py-2 text-[13px] text-soft">
          {viewer.owner
            ? t.post.unsupported(post.type, <UpdateLink />)
            : t.post.unsupportedVisitor((text) => (
                <a href={post.url} className="font-medium text-accent hover:underline">
                  {text}
                </a>
              ))}
        </div>
      )}
    </>
  )
}
