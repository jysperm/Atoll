import { useEffect, useMemo, useRef, useState } from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { AtSign, Bot, ChevronDown, Ellipsis, Globe, Heading, ImagePlus, Lock, Quote as QuoteIcon, UserCheck, Users, X } from 'lucide-react'
import { call, errorMessage, upload, useRefresh } from '../lib/api'
import { cx, displayName } from '../lib/format'
import type { AudienceKind, Group, GroupRef, Media, Post, Quote } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { isShortQuote, QuoteCard } from './QuoteCard'
import { Avatar, Button, Choices, Dialog, ErrorNote, Field, IconButton, Input, Menu, Spinner } from './ui'

interface Attached {
  key: number
  file?: File
  media?: Media
  preview: string
  alt: string
  uploading: boolean
}

interface Props {
  // Replying to this post: the reply goes to the same circle as the original,
  // unless switched to quoting it on the owner's own timeline.
  replyTo?: Post
  // Posting in this group.
  group?: GroupRef
  // Posting in one of these groups; the writer picks which.
  groups?: GroupRef[]
  // Editing this post instead of writing a new one.
  edit?: Post
  placeholder?: string
  autoFocus?: boolean
  // Without the avatar and with a tighter layout, for use under a post.
  compact?: boolean
  onDone?: (post: Post) => void
  onCancel?: () => void
}

const audienceLabels: Record<AudienceKind, string> = {
  public: 'Everyone',
  following: 'People I follow',
  direct: 'Specific people',
  group: 'A group’s members',
}

export function AudienceIcon({ kind, className }: { kind: AudienceKind; className?: string }) {
  const Icon = kind === 'public' ? Globe : kind === 'following' ? UserCheck : kind === 'direct' ? AtSign : Users
  return <Icon className={className ?? 'size-3.5'} aria-hidden />
}

// The name last given for what helped publish a post, offered the next time.
const assistedByKey = 'atoll.assisted-by'

// A link as the quote prompt names it: without the scheme, with the query,
// since links to one page often differ only there.
function linkLabel(url: string): string {
  const label = url.replace(/^https?:\/\//, '').replace(/\/$/, '')
  return label.length > 56 ? label.slice(0, 55) + '…' : label
}

function normalizeURL(raw: string): string | null {
  let cleaned = raw.trim()
  while (cleaned.length > 0) {
    const last = cleaned[cleaned.length - 1]
    if (/[.,;:!?>'"\]]/.test(last)) {
      cleaned = cleaned.slice(0, -1)
      continue
    }
    if (last === ')' && (cleaned.match(/\(/g)?.length ?? 0) < (cleaned.match(/\)/g)?.length ?? 0)) {
      cleaned = cleaned.slice(0, -1)
      continue
    }
    break
  }
  try {
    const u = new URL(cleaned)
    if ((u.protocol === 'http:' || u.protocol === 'https:') && u.host) return u.toString()
  } catch {
    // Ignore malformed URLs while typing.
  }
  return null
}

// Extracts http(s) links from Markdown text in order, ignoring code blocks,
// inline code and image destinations.
function extractLinks(content: string): string[] {
  if (!content || !/https?:\/\//.test(content)) return []
  const stripped = content
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/`[^`\n]+`/g, ' ')
    .replace(/!\[[^\]]*\]\([^)]+\)/g, ' ')
  const seen = new Set<string>()
  const out: string[] = []
  for (const match of stripped.matchAll(/\[[^\]]*\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>]+)/g)) {
    const url = normalizeURL(match[1] ?? match[2])
    if (url && !seen.has(url)) {
      seen.add(url)
      out.push(url)
    }
  }
  return out
}

function parseDomains(value: string): string[] {
  return value
    .split(/[\s,]+/)
    .map((part) => part.trim().replace(/^@/, '').replace(/^https?:\/\//, '').replace(/\/.*$/, '').toLowerCase())
    .filter(Boolean)
}

// Safe default audience when switching a reply to a quote: keep restricted
// posts in the same circle unless the author explicitly widens it.
function defaultQuoteAudience(post: Post): { kind: AudienceKind; to: string; group: string } {
  if (post.visibility !== 'restricted') return { kind: 'public', to: '', group: '' }
  if (post.group) return { kind: 'group', to: '', group: post.group.url }
  if (post.mine && post.audience) {
    return { kind: post.audience.kind, to: (post.audience.to ?? []).join(', '), group: post.audience.group ?? '' }
  }
  return { kind: 'direct', to: post.author.domain, group: '' }
}

export function Composer({ replyTo, group: fixedGroup, groups: choices, edit, placeholder, autoFocus, compact, onDone, onCancel }: Props) {
  const viewer = useViewer()
  const refresh = useRefresh()
  const textarea = useRef<HTMLTextAreaElement>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const nextKey = useRef(1)

  const [content, setContent] = useState(edit?.content ?? '')
  const [title, setTitle] = useState(edit?.title ?? '')
  const [withTitle, setWithTitle] = useState(!!edit?.title)
  const [attached, setAttached] = useState<Attached[]>(() =>
    (edit?.media ?? []).map((media, i) => ({ key: -1 - i, media, preview: media.url, alt: media.alt ?? '', uploading: false })),
  )
  const [quotes, setQuotes] = useState<string[]>(() =>
    edit ? (edit.quotes?.map((q) => q.url) ?? edit.refs?.filter((r) => r.rel === 'quote').map((r) => r.url) ?? []) : [],
  )
  const [asQuote, setAsQuote] = useState(false)
  const [addingQuote, setAddingQuote] = useState(false)
  const [audience, setAudience] = useState<AudienceKind>(edit?.audience?.kind ?? 'public')
  const [to, setTo] = useState((edit?.audience?.to ?? []).join(', '))
  const [audienceGroup, setAudienceGroup] = useState(edit?.audience?.group ?? '')
  const [picking, setPicking] = useState(false)
  const [chosenGroup, setChosenGroup] = useState('')
  const group = fixedGroup ?? choices?.find((g) => g.url === chosenGroup) ?? choices?.[0]
  const [describing, setDescribing] = useState<Attached | null>(null)
  // null without the mark of AI or automation; otherwise what helped, which may be empty.
  const [assisted, setAssisted] = useState<string | null>(edit?.assisted ? (edit.assisted_by ?? '') : null)
  const [markingAssisted, setMarkingAssisted] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [focused, setFocused] = useState(!!autoFocus || !!edit)

  // Where the post goes is fixed when replying (unless switched to a quote),
  // posting in a group, or editing something that was posted in one.
  const fixedAudience = (!!replyTo && !asQuote) || !!group || !!edit?.group
  const groups = useQuery({
    queryKey: ['group', 'list'],
    queryFn: () => call<{ groups: Group[] }>('group_list'),
    enabled: picking || (asQuote && audience === 'group'),
  })
  const joined = (groups.data?.groups ?? []).filter((g) => g.mine || g.status === 'active')

  useEffect(() => {
    const el = textarea.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, 480) + 'px'
  }, [content])

  useEffect(() => {
    if (autoFocus) textarea.current?.focus()
  }, [autoFocus])

  const addFiles = async (files: FileList | File[]) => {
    setError('')
    for (const file of Array.from(files)) {
      const key = nextKey.current++
      const preview = file.type.startsWith('image/') ? URL.createObjectURL(file) : ''
      setAttached((list) => [...list, { key, file, preview, alt: '', uploading: true }])
      try {
        const media = await upload(file)
        setAttached((list) => list.map((a) => (a.key === key ? { ...a, media, uploading: false } : a)))
      } catch (err) {
        setAttached((list) => list.filter((a) => a.key !== key))
        setError(errorMessage(err))
      }
    }
  }

  // The description is stored with the file, so changing it stores the file again.
  const describe = async (item: Attached, alt: string) => {
    setDescribing(null)
    if (alt === item.alt) return
    if (!item.file) {
      setError('Descriptions can only be changed on newly added media. Remove it and add it again.')
      return
    }
    setAttached((list) => list.map((a) => (a.key === item.key ? { ...a, alt, uploading: true } : a)))
    try {
      const media = await upload(item.file, alt)
      setAttached((list) => list.map((a) => (a.key === item.key ? { ...a, media, uploading: false } : a)))
    } catch (err) {
      setAttached((list) => list.map((a) => (a.key === item.key ? { ...a, alt: item.alt, uploading: false } : a)))
      setError(errorMessage(err))
    }
  }

  // Previews already known from the post being replied to or edited.
  const seededQuotes = useMemo(() => {
    const map = new Map<string, Quote>()
    for (const q of edit?.quotes ?? []) {
      if (q.post || q.preview) map.set(q.url, q)
    }
    if (replyTo) map.set(replyTo.url, { url: replyTo.url, post: replyTo })
    return map
  }, [edit, replyTo])

  const shownQuotes = useMemo(
    () => (replyTo && asQuote ? [replyTo.url, ...quotes.filter((u) => u !== replyTo.url)] : quotes),
    [replyTo, asQuote, quotes],
  )

  const quoteQueries = useQueries({
    queries: shownQuotes.map((url) => {
      const seeded = seededQuotes.get(url)
      return {
        queryKey: ['quote_preview', url],
        queryFn: () => call<Quote>('quote_preview', { url }),
        initialData: seeded,
        enabled: !seeded,
        staleTime: 5 * 60_000,
        retry: false,
      }
    }),
  })

  const focusInput = () => requestAnimationFrame(() => textarea.current?.focus())

  const setReplyMode = (mode: 'reply' | 'quote') => {
    if (!replyTo) return
    const next = mode === 'quote'
    if (next && !asQuote) {
      const def = defaultQuoteAudience(replyTo)
      setAudience(def.kind)
      setTo(def.to)
      setAudienceGroup(def.group)
    }
    setAsQuote(next)
    focusInput()
  }

  const addQuote = (url: string) => {
    const normalized = normalizeURL(url)
    if (!normalized) return
    if (replyTo && normalized === replyTo.url) {
      if (!asQuote) setReplyMode('quote')
      else focusInput()
      return
    }
    setQuotes((list) => (list.includes(normalized) ? list : [...list, normalized]))
    focusInput()
  }
  const removeQuote = (url: string) => {
    if (replyTo && asQuote && url === replyTo.url) {
      setAsQuote(false)
      focusInput()
      return
    }
    setQuotes((list) => list.filter((u) => u !== url))
    focusInput()
  }

  const suggestedLinks = useMemo(() => extractLinks(content).filter((u) => !shownQuotes.includes(u)), [content, shownQuotes])

  const uploading = attached.some((a) => a.uploading)
  const empty = !content.trim() && attached.length === 0 && !(withTitle && title.trim())
  const audienceIncomplete =
    !fixedAudience && ((audience === 'direct' && parseDomains(to).length === 0) || (audience === 'group' && !audienceGroup))

  const submit = async () => {
    if (busy || uploading || empty || audienceIncomplete) return
    setBusy(true)
    setError('')
    const media = attached.map((a) => a.media?.id).filter(Boolean) as string[]
    const articleTitle = withTitle ? title.trim() : ''
    try {
      let post: Post
      if (edit) {
        post = await call<Post>('post_update', {
          url: edit.url,
          content,
          title: articleTitle,
          type: articleTitle ? 'article' : edit.type === 'article' ? 'note' : edit.type,
          media,
          quotes: shownQuotes,
          assisted: assisted !== null,
          assisted_by: assisted ?? '',
          ...(fixedAudience ? {} : { audience, to: parseDomains(to), audience_group: audienceGroup }),
        })
      } else {
        const refs = [...(replyTo && !asQuote ? [{ rel: 'reply', url: replyTo.url }] : []), ...shownQuotes.map((url) => ({ rel: 'quote', url }))]
        post = await call<Post>('post_create', {
          content,
          title: articleTitle || undefined,
          type: articleTitle ? 'article' : undefined,
          media,
          refs: refs.length > 0 ? refs : undefined,
          group: group?.url,
          assisted: assisted !== null || undefined,
          assisted_by: assisted || undefined,
          ...(fixedAudience ? {} : { audience, to: parseDomains(to), audience_group: audienceGroup || undefined }),
        })
        setContent('')
        setTitle('')
        setWithTitle(false)
        setAttached([])
        setQuotes([])
        setAsQuote(false)
        setAssisted(null)
        setFocused(false)
      }
      await refresh()
      onDone?.(post)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const expanded = focused || !empty || !!edit
  const groupPicker = choices && choices.length > 1 && (
    <span className="relative inline-flex">
      <select
        aria-label="Group to post in"
        value={group?.url}
        onChange={(event) => setChosenGroup(event.target.value)}
        className="h-8.5 max-w-44 cursor-pointer appearance-none truncate rounded-full border border-line bg-surface pr-8 pl-3.5 text-[13px] font-medium text-accent hover:bg-sunken"
      >
        {choices.map((g) => (
          <option key={g.url} value={g.url}>
            {g.name}
          </option>
        ))}
      </select>
      <ChevronDown className="pointer-events-none absolute top-2.5 right-3 size-3.5 text-accent" />
    </span>
  )
  const audienceGroupName = joined.find((g) => g.url === audienceGroup)?.name

  return (
    <div
      className={cx('flex gap-3', compact ? 'pt-3' : replyTo ? 'px-4 py-3' : 'px-4 py-3.5', !expanded && 'items-center')}
      onDragOver={(event) => event.preventDefault()}
      onDrop={(event) => {
        event.preventDefault()
        if (event.dataTransfer.files.length) addFiles(event.dataTransfer.files)
      }}
    >
      {!compact && !edit && <Avatar person={viewer.profile} size={replyTo ? 32 : 40} />}
      <div className="min-w-0 flex-1">
        {replyTo && asQuote && (
          <div className="mb-1 flex items-start gap-1.5 text-[13px] text-muted">
            <QuoteIcon className="mt-[3px] size-3.5 shrink-0" />
            <span>
              {replyTo.visibility === 'restricted'
                ? !replyTo.group && !replyTo.mine
                  ? 'Restricted post — only visible to its author by default'
                  : 'Restricted post — kept to the same audience by default'
                : 'Quoting on your timeline instead of replying'}
            </span>
          </div>
        )}
        {withTitle && (
          <input
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            placeholder="Title"
            maxLength={300}
            className="mb-1 w-full bg-transparent text-lg font-semibold placeholder:text-muted focus-visible:outline-none"
          />
        )}
        <textarea
          ref={textarea}
          value={content}
          rows={expanded && !compact ? 3 : 1}
          placeholder={
            placeholder ??
            (replyTo
              ? asQuote
                ? 'Add a comment…'
                : `Reply to ${displayName(replyTo.author)}`
              : choices
                ? 'Write to a group'
                : group
                  ? `Write to ${group.name ?? 'the group'}`
                  : 'What’s on your mind?')
          }
          onChange={(event) => setContent(event.target.value)}
          onFocus={() => setFocused(true)}
          onPaste={(event) => {
            const files = Array.from(event.clipboardData.files)
            if (files.length) {
              event.preventDefault()
              addFiles(files)
            }
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
              event.preventDefault()
              submit()
            }
          }}
          className={cx(
            'block w-full resize-none bg-transparent text-[16px] leading-relaxed placeholder:text-muted focus-visible:outline-none',
            replyTo && !expanded ? 'rounded-full border border-line px-4 py-1.5' : 'py-1.5',
          )}
        />

        {attached.length > 0 && (
          <div className="mt-2 flex flex-wrap gap-2">
            {attached.map((item) => (
              <div key={item.key} className="group relative size-24 overflow-hidden rounded-xl border border-line bg-sunken">
                {item.preview ? (
                  <img src={item.preview} alt={item.alt} className="size-full object-cover" />
                ) : (
                  <div className="flex size-full items-center justify-center px-2 text-center text-xs text-muted">
                    {item.file?.name ?? item.media?.mime}
                  </div>
                )}
                {item.uploading && (
                  <div className="absolute inset-0 flex items-center justify-center bg-surface/70">
                    <Spinner />
                  </div>
                )}
                <button
                  type="button"
                  aria-label="Remove"
                  onClick={() => setAttached((list) => list.filter((a) => a.key !== item.key))}
                  className="absolute top-1 right-1 flex size-6 items-center justify-center rounded-full bg-black/60 text-white hover:bg-black/80"
                >
                  <X className="size-3.5" />
                </button>
                {item.file && !item.uploading && (
                  <button
                    type="button"
                    onClick={() => setDescribing(item)}
                    className={cx(
                      'absolute bottom-1 left-1 rounded-md px-1.5 py-0.5 text-[10px] font-semibold tracking-wide',
                      item.alt ? 'bg-accent text-on-accent' : 'bg-black/60 text-white hover:bg-black/80',
                    )}
                  >
                    ALT
                  </button>
                )}
              </div>
            ))}
          </div>
        )}

        {shownQuotes.length > 0 && (
          <div>
            {shownQuotes.map((url, i) => {
              const q = quoteQueries[i]
              const resolved = q?.data ?? { url }
              const short = isShortQuote(resolved, i > 0)
              const note =
                !q?.isFetching && !resolved.post && !resolved.preview
                  ? resolved.error || (q?.isError ? 'Could not load preview' : 'No preview available')
                  : undefined
              const warning = !!note && note !== 'No preview available'
              return (
                <div key={url} className={cx('relative', i === 0 ? 'mt-2.5' : 'mt-1.5')}>
                  <QuoteCard quote={resolved} compact={i > 0} interactive={false} paddedRight note={note} warning={warning} />
                  {q?.isFetching && (
                    <span
                      className={cx(
                        'pointer-events-none absolute right-9 flex size-5 items-center justify-center rounded-full bg-surface/80',
                        short ? 'top-1/2 -translate-y-1/2' : 'top-2.5',
                      )}
                    >
                      <Spinner className="size-3.5" />
                    </span>
                  )}
                  <button
                    type="button"
                    aria-label="Remove quote"
                    title="Remove quote"
                    onClick={() => removeQuote(url)}
                    className={cx(
                      'absolute right-2 flex size-6 items-center justify-center rounded-full bg-sunken text-muted transition-colors hover:bg-line hover:text-ink',
                      short ? 'top-1/2 -translate-y-1/2' : 'top-2',
                    )}
                  >
                    <X className="size-3.5" />
                  </button>
                </div>
              )
            })}
          </div>
        )}
        {suggestedLinks.length === 1 && (
          <div className="mt-2 flex">
            <button
              type="button"
              onClick={() => addQuote(suggestedLinks[0])}
              className="inline-flex max-w-full items-center gap-1.5 rounded-full border border-line bg-sunken/60 px-2.5 py-1 text-[13px] text-soft transition-colors hover:border-accent/40 hover:bg-accent-soft hover:text-accent"
            >
              <QuoteIcon className="size-3.5 shrink-0" />
              <span className="truncate">Quote {linkLabel(suggestedLinks[0])}</span>
            </button>
          </div>
        )}
        {suggestedLinks.length > 1 && (
          <div className="mt-2 flex">
            <Menu
              text
              label="Quote a link from your post"
              align="start"
              className="h-7 max-w-full gap-1.5 rounded-full border border-line bg-sunken/60 px-2.5 text-[13px] font-normal text-soft hover:border-accent/40 hover:bg-accent-soft hover:text-accent"
              items={suggestedLinks.map((url) => ({ label: linkLabel(url), onSelect: () => addQuote(url) }))}
            >
              <QuoteIcon className="size-3.5 shrink-0" />
              <span className="truncate">Quote a link</span>
              <ChevronDown className="size-3.5 shrink-0" />
            </Menu>
          </div>
        )}

        {assisted !== null && (
          <div className="mt-2 flex">
            <span className="inline-flex max-w-full items-center gap-1 rounded-full bg-sunken py-0.5 pr-0.5 pl-2.5 text-[13px] text-muted">
              <button type="button" onClick={() => setMarkingAssisted(true)} className="inline-flex min-w-0 items-center gap-1.5 hover:text-ink">
                <Bot className="size-3.5 shrink-0" />
                <span className="truncate">Assisted by {assisted || 'AI or automation'}</span>
              </button>
              <button
                type="button"
                aria-label="Remove the mark"
                title="Remove the mark"
                onClick={() => setAssisted(null)}
                className="flex size-6 shrink-0 items-center justify-center rounded-full hover:bg-line hover:text-ink"
              >
                <X className="size-3.5" />
              </button>
            </span>
          </div>
        )}

        <ErrorNote className="mt-2">{error}</ErrorNote>

        {expanded && (
          <div className="mt-2 flex flex-wrap items-center gap-1">
            <input
              ref={fileInput}
              type="file"
              multiple
              hidden
              accept="image/jpeg,image/png,image/gif,image/webp,video/mp4,video/webm,audio/mpeg,audio/wav,audio/ogg"
              onChange={(event) => {
                if (event.target.files?.length) addFiles(event.target.files)
                event.target.value = ''
              }}
            />
            <IconButton label="Add photos, video or audio" onClick={() => fileInput.current?.click()} className="-ml-2 text-accent">
              <ImagePlus className="size-4.5" />
            </IconButton>
            {replyTo ? (
              <IconButton
                label={asQuote ? 'Switch back to reply' : 'Quote on your timeline instead'}
                aria-pressed={asQuote}
                active={asQuote}
                onClick={() => setReplyMode(asQuote ? 'reply' : 'quote')}
              >
                <QuoteIcon className="size-4.5" />
              </IconButton>
            ) : (
              <IconButton label="Quote a post or web page" onClick={() => setAddingQuote(true)}>
                <QuoteIcon className="size-4.5" />
              </IconButton>
            )}
            {!replyTo && (
              <IconButton
                label={withTitle ? 'Remove the title' : 'Add a title, for a longer piece'}
                active={withTitle}
                onClick={() => setWithTitle((v) => !v)}
              >
                <Heading className="size-4.5" />
              </IconButton>
            )}
            <Menu
              label="More options"
              align="start"
              className="text-accent"
              items={[
                replyTo && { label: 'Quote a link…', icon: <QuoteIcon />, onSelect: () => setAddingQuote(true) },
                { label: 'Assisted by AI or a bot', icon: <Bot />, checked: assisted !== null, onSelect: () => setMarkingAssisted(true) },
              ]}
            >
              <Ellipsis className="size-4.5" />
            </Menu>

            {fixedAudience ? (
              <span className="ml-1 inline-flex items-center gap-1.5 text-[13px] text-muted">
                {replyTo ? (
                  replyTo.visibility === 'restricted' && (
                    <>
                      <Lock className="size-3.5" /> Seen by the same people as the original
                    </>
                  )
                ) : choices ? null : (
                  <>
                    <Users className="size-3.5" /> {group?.name ?? edit?.group?.name ?? 'Group'}
                  </>
                )}
              </span>
            ) : (
              <button
                type="button"
                onClick={() => setPicking(true)}
                className="ml-1 inline-flex h-8 items-center gap-1.5 rounded-full px-2.5 text-[13px] font-medium text-accent transition-colors hover:bg-accent-soft"
              >
                <AudienceIcon kind={audience} />
                {audience === 'group' && audienceGroupName ? `Members of ${audienceGroupName}` : audienceLabels[audience]}
              </button>
            )}

            <div className="ml-auto flex items-center gap-2">
              {groupPicker}
              {onCancel && (
                <Button size="sm" variant="ghost" onClick={onCancel}>
                  Cancel
                </Button>
              )}
              <Button size="sm" variant="primary" busy={busy} disabled={empty || uploading || audienceIncomplete} onClick={submit}>
                {edit ? 'Save' : replyTo && !asQuote ? 'Reply' : 'Post'}
              </Button>
            </div>
          </div>
        )}
      </div>
      {!expanded && !compact && (
        <div className="flex shrink-0 items-center gap-2">
          {groupPicker && <span className="flex max-sm:hidden">{groupPicker}</span>}
          <Button variant="primary" onClick={() => textarea.current?.focus()}>
            {replyTo ? 'Reply' : 'Post'}
          </Button>
        </div>
      )}

      <Dialog open={picking} onClose={() => setPicking(false)} title="Who can see this?">
        <Choices<AudienceKind>
          name="audience"
          value={audience}
          onChange={setAudience}
          options={[
            { value: 'public', label: 'Everyone', hint: 'Shown on your site and to all who follow you.' },
            { value: 'following', label: 'People I follow', hint: 'Only the people you follow can read it.' },
            { value: 'direct', label: 'Specific people', hint: 'Only the people you name.' },
            { value: 'group', label: 'A group’s members', hint: 'Shown on your own timeline, to members of one group.' },
          ]}
        />
        {audience === 'direct' && (
          <div className="mt-4">
            <Field label="Domains" hint="Separate several with commas.">
              <Input value={to} onChange={(event) => setTo(event.target.value)} placeholder="alice.example, bob.example" autoFocus />
            </Field>
          </div>
        )}
        {audience === 'group' && (
          <div className="mt-4">
            {groups.isLoading ? (
              <Spinner />
            ) : joined.length === 0 ? (
              <p className="text-sm text-muted">You are not in any group yet.</p>
            ) : (
              <Field label="Group">
                <select
                  value={audienceGroup}
                  onChange={(event) => setAudienceGroup(event.target.value)}
                  className="w-full rounded-xl border border-line bg-surface px-3 py-2 text-[15px]"
                >
                  <option value="">Choose a group…</option>
                  {joined.map((g) => (
                    <option key={g.url} value={g.url}>
                      {g.name}
                    </option>
                  ))}
                </select>
              </Field>
            )}
          </div>
        )}
        <div className="mt-5 flex justify-end">
          <Button variant="primary" onClick={() => setPicking(false)}>
            Done
          </Button>
        </div>
      </Dialog>

      {addingQuote && (
        <QuoteDialog
          onClose={() => setAddingQuote(false)}
          onAdd={(url) => {
            addQuote(url)
            setAddingQuote(false)
          }}
        />
      )}
      {markingAssisted && (
        <AssistedDialog
          value={assisted}
          onClose={() => setMarkingAssisted(false)}
          onSave={(name) => {
            setMarkingAssisted(false)
            setAssisted(name)
            if (name !== null) localStorage.setItem(assistedByKey, name)
          }}
        />
      )}
      {describing && <DescribeDialog item={describing} onClose={() => setDescribing(null)} onSave={(alt) => describe(describing, alt)} />}
    </div>
  )
}

function QuoteDialog({ onClose, onAdd }: { onClose: () => void; onAdd: (url: string) => void }) {
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const add = () => {
    const normalized = normalizeURL(url)
    if (!normalized) {
      setError('Enter a full web address starting with https:// or http://')
      return
    }
    onAdd(normalized)
  }
  return (
    <Dialog open onClose={onClose} title="Quote a post or web page">
      <p className="mb-4 text-sm text-soft">Paste the address of an Atoll post or any web page to quote it in your post.</p>
      <Field label="Address">
        <Input
          value={url}
          onChange={(event) => {
            setUrl(event.target.value)
            setError('')
          }}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault()
              add()
            }
          }}
          placeholder="https://example.com/posts/…"
          autoFocus
        />
      </Field>
      <ErrorNote className="mt-2">{error}</ErrorNote>
      <div className="mt-5 flex justify-end gap-2">
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="primary" disabled={!url.trim()} onClick={add}>
          Add quote
        </Button>
      </div>
    </Dialog>
  )
}

function DescribeDialog({ item, onClose, onSave }: { item: Attached; onClose: () => void; onSave: (alt: string) => void }) {
  const [alt, setAlt] = useState(item.alt)
  return (
    <Dialog open onClose={onClose} title="Describe this image">
      {item.preview && <img src={item.preview} alt="" className="mb-4 max-h-56 w-full rounded-xl object-contain" />}
      <Field label="Description" hint="Read aloud to people who cannot see the image.">
        <textarea
          value={alt}
          onChange={(event) => setAlt(event.target.value)}
          rows={3}
          maxLength={1000}
          autoFocus
          className="w-full resize-none rounded-xl border border-line bg-surface px-3.5 py-2 text-[15px] focus:border-accent focus-visible:outline-none"
        />
      </Field>
      <div className="mt-5 flex justify-end gap-2">
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="primary" onClick={() => onSave(alt.trim())}>
          Save
        </Button>
      </div>
    </Dialog>
  )
}

function AssistedDialog({ value, onClose, onSave }: { value: string | null; onClose: () => void; onSave: (name: string | null) => void }) {
  const [name, setName] = useState(value ?? localStorage.getItem(assistedByKey) ?? '')
  const save = () => onSave(name.trim().replace(/\s+/g, ' '))
  return (
    <Dialog open onClose={onClose} title="Assisted by AI or a bot">
      <p className="mb-4 text-sm text-soft">Readers see a mark beside the post that says AI or automation helped publish it.</p>
      <Field label="Tool or model" hint="Optional.">
        <Input
          value={name}
          onChange={(event) => setName(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') {
              event.preventDefault()
              save()
            }
          }}
          maxLength={64}
          placeholder="Claude Opus 5.5"
          autoFocus
        />
      </Field>
      <div className="mt-5 flex gap-2">
        {value !== null && (
          <Button variant="ghost" onClick={() => onSave(null)}>
            Remove the mark
          </Button>
        )}
        <span className="flex-1" />
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="primary" onClick={save}>
          {value === null ? 'Add the mark' : 'Save'}
        </Button>
      </div>
    </Dialog>
  )
}
