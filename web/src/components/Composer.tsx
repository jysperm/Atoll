import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { AtSign, Bot, BotOff, Check, ChevronDown, Ellipsis, GalleryHorizontalEnd, Globe, Heading, ImagePlus, LocateFixed, Lock, MapPin, Quote as QuoteIcon, Trash2, TriangleAlert, UserCheck, Users, X } from 'lucide-react'
import { call, errorMessage, upload, useRefresh } from '../lib/api'
import { clearDraft, loadDraft, useSavedDraft, type Draft } from '../lib/draft'
import { cx, displayName, hostOf, placeName, warningLabel } from '../lib/format'
import { t } from '../lib/i18n'
import type { AudienceKind, Group, GroupRef, PersonProfile, Post, PostLocation, Quote } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { warnings, type Warning } from '../lib/warnings'
import { Attachments, type Attached } from './Attachments'
import { CollectionPicker } from './Collections'
import { DomainInput, parseDomains } from './DomainInput'
import { matchPeople, useFollowing, usePeopleSuggestions } from './PeopleSuggestions'
import { isShortQuote, QuoteCard } from './QuoteCard'
import { Avatar, Button, Choices, Dialog, ErrorNote, Field, fieldText, IconButton, Input, Menu, Spinner } from './ui'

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
  // What a new post starts with, kept as a draft under a name of its own.
  start?: Partial<Draft> & { key: string }
  // At the bottom of a chat, where what replyTo is changes as messages come in.
  chat?: ChatPlace
  // Without the avatar and with a tighter layout, for use under a post.
  compact?: boolean
  onDone?: (post: Post) => void
  onCancel?: () => void
}

interface ChatPlace {
  key: string
  // What the owner last said about agents above the post being answered.
  standing: Post['agents']
}

export function AudienceIcon({ kind, className }: { kind: AudienceKind; className?: string }) {
  const Icon = kind === 'public' ? Globe : kind === 'following' ? UserCheck : kind === 'direct' ? AtSign : kind === 'self' ? Lock : Users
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

// The domains that a text mentions, as the instance finds them.
function mentionsIn(content: string): string[] {
  const found = content.toLowerCase().matchAll(/(?:^|[\s([{>])@([a-z0-9][a-z0-9.-]*[a-z0-9](?::\d{1,5})?)/g)
  return [...new Set([...found].map((match) => match[1]).filter((domain) => /[.:]/.test(domain)))]
}

// The mention the caret is at the end of, while it is being written. What may
// come before one is as the instance has it when it links mentions.
function mentionAt(content: string, caret: number): { start: number; typed: string } | null {
  const match = /(?:^|[\s([{>])@([^\s@]+)$/.exec(content.slice(0, caret))
  return match && { start: caret - match[1].length, typed: match[1] }
}

// Where the line with this character is on the screen. A textarea does not say,
// so its text is laid out once more in an element of the same shape.
function lineAt(textarea: HTMLTextAreaElement, index: number): { top: number; bottom: number } {
  const style = getComputedStyle(textarea)
  const copy = document.createElement('div')
  for (const name of ['font', 'letter-spacing', 'line-height', 'padding', 'border', 'box-sizing', 'tab-size']) copy.style.setProperty(name, style.getPropertyValue(name))
  Object.assign(copy.style, { position: 'absolute', visibility: 'hidden', whiteSpace: 'pre-wrap', overflowWrap: 'break-word', width: style.width })
  const mark = document.createElement('span')
  mark.textContent = textarea.value.slice(index).match(/^\S*/)![0] || '.'
  copy.append(textarea.value.slice(0, index), mark)
  document.body.append(copy)
  const lines = mark.getClientRects()
  const last = lines[lines.length - 1]
  const offset = textarea.getBoundingClientRect().top - textarea.scrollTop - copy.getBoundingClientRect().top
  copy.remove()
  return { top: last.top + offset, bottom: last.bottom + offset }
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

export function Composer(props: Props) {
  const { replyTo, group, groups, edit, start, chat } = props
  const draftKey = chat ? `chat:${chat.key}` : start ? start.key : edit ? `edit:${edit.url}` : replyTo ? `reply:${replyTo.url}` : group ? `group:${group.url}` : groups ? 'groups' : 'post'
  return <ComposerForm key={draftKey} draftKey={draftKey} {...props} />
}

function ComposerForm({ draftKey, replyTo, group: fixedGroup, groups: choices, edit, start, chat, placeholder, autoFocus, compact, onDone, onCancel }: Props & { draftKey: string }) {
  const viewer = useViewer()
  const refresh = useRefresh()
  const textarea = useRef<HTMLTextAreaElement>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const nextKey = useRef(1)

  // As it was when editing started, even if the post is reloaded meanwhile.
  const [editBase] = useState(edit && (edit.modified_at ?? edit.published_at))
  const [original] = useState<Draft>(() => ({
    content: edit?.content ?? start?.content ?? '',
    title: edit?.title ?? '',
    withTitle: !!edit?.title,
    media: edit?.media ?? [],
    quotes: edit ? (edit.quotes?.map((q) => q.url) ?? edit.refs?.filter((r) => r.rel === 'quote').map((r) => r.url) ?? []) : [],
    asQuote: false,
    audience: edit?.audience?.kind ?? start?.audience ?? 'public',
    to: edit ? (edit.audience?.to ?? []).join(', ') : (start?.to ?? ''),
    audienceGroup: edit?.audience?.group ?? '',
    chosenGroup: '',
    assisted: edit?.assisted ? (edit.assisted_by ?? '') : null,
    location: edit?.location ?? null,
    warning: edit?.warning ?? '',
    agents: edit?.agents ?? start?.agents ?? '',
    collections: [],
  }))
  const [initial] = useState(() => loadDraft(draftKey, editBase) ?? original)

  const [content, setContent] = useState(initial.content)
  const [title, setTitle] = useState(initial.title)
  const [withTitle, setWithTitle] = useState(initial.withTitle)
  const [attached, setAttached] = useState<Attached[]>(() =>
    initial.media.map((media, i) => ({
      key: -1 - i,
      media,
      preview: media.mime.startsWith('image/') ? (media.thumbnail ?? media.url) : '',
      alt: media.alt ?? '',
      uploading: false,
    })),
  )
  const [quotes, setQuotes] = useState(initial.quotes)
  const [asQuote, setAsQuote] = useState(initial.asQuote)
  const [addingQuote, setAddingQuote] = useState(false)
  const [audience, setAudience] = useState(initial.audience)
  const [to, setTo] = useState(initial.to)
  const [audienceGroup, setAudienceGroup] = useState(initial.audienceGroup)
  const [picking, setPicking] = useState(false)
  const [chosenGroup, setChosenGroup] = useState(initial.chosenGroup)
  const group = fixedGroup ?? choices?.find((g) => g.url === chosenGroup) ?? choices?.[0]
  const [describing, setDescribing] = useState<Attached | null>(null)
  // null without the mark of AI or automation; otherwise what helped, which may be empty.
  const [assisted, setAssisted] = useState(initial.assisted)
  const [markingAssisted, setMarkingAssisted] = useState(false)
  const [location, setLocation] = useState(initial.location ?? null)
  const [locating, setLocating] = useState(false)
  const [warning, setWarning] = useState(initial.warning ?? '')
  const [addingWarning, setAddingWarning] = useState(false)
  const [agents, setAgents] = useState(initial.agents ?? '')
  const [collections, setCollections] = useState(initial.collections)
  const [collecting, setCollecting] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [focused, setFocused] = useState(!!autoFocus || !!edit)

  // Where the post goes is fixed when replying (unless switched to a quote),
  // posting in a group, or editing something that was posted in one.
  const fixedAudience = (!!replyTo && !asQuote) || !!group || !!edit?.group
  const groups = useQuery({
    queryKey: ['group', 'list'],
    queryFn: () => call<{ groups: Group[] }>('group_list'),
    enabled: picking || audience === 'group',
  })
  const joined = (groups.data?.groups ?? []).filter((g) => g.mine || g.status === 'active')

  useEffect(() => {
    const el = textarea.current
    if (!autoFocus || !el) return
    el.focus()
    el.setSelectionRange(el.value.length, el.value.length)
  }, [autoFocus])

  const [caret, setCaret] = useState(0)
  const pickedCaret = useRef<number | null>(null)
  const mention = mentionAt(content, caret)
  const following = useFollowing(!!mention)
  const mentionGroup = (group ?? replyTo?.group ?? edit?.group)?.url
  const members = useQuery({
    queryKey: ['group', 'detail', mentionGroup],
    queryFn: () => call<Group>('group_get', { url: mentionGroup }),
    enabled: !!mention && !!mentionGroup,
    staleTime: 5 * 60_000,
    retry: false,
  })
  const known = [
    ...[replyTo?.author, edit?.reply_to?.author].filter((p) => !!p),
    ...(members.data ? [members.data.owner, ...(members.data.members ?? []).filter((m) => m.status === 'active')] : []),
    ...following,
  ]
  const mentionable = mention ? matchPeople(known, mention.typed, new Set([viewer.profile.domain])) : []
  const mentions = usePeopleSuggestions(
    mentionable,
    mention?.typed ?? '',
    (person) => {
      if (!mention) return
      const before = content.slice(0, mention.start) + person.domain
      const after = content.slice(caret)
      const next = before.length + 1
      setContent(before + (/^\s/.test(after) ? '' : ' ') + after)
      setCaret(next)
      pickedCaret.current = next
    },
    () => lineAt(textarea.current!, mention?.start ?? 0),
  )
  // Before the next key can arrive, which would otherwise land in the wrong place.
  useLayoutEffect(() => {
    if (pickedCaret.current === null) return
    textarea.current?.setSelectionRange(pickedCaret.current, pickedCaret.current)
    pickedCaret.current = null
  }, [content])

  // Whose agent the post can ask: those it mentions, or whom it answers.
  const mentioned = useMemo(() => mentionsIn(content).filter((domain) => domain !== viewer.domain), [content, viewer.domain])
  const target = replyTo && !asQuote ? replyTo.url : edit?.refs?.find((r) => r.rel === 'reply')?.url
  const spokenTo = target ? [hostOf(target), ...((replyTo ?? edit)?.audience?.to ?? [])] : []
  const addressed = [...new Set([...mentioned, ...spokenTo])].filter((domain) => domain !== viewer.domain)
  const alone = !fixedAudience && audience === 'self'
  const asks = agents === 'ask' && (alone || addressed.length === 0) ? '' : agents
  const typing = mention && mention.typed.toLowerCase()
  const askable = addressed.filter((domain) => domain !== typing)
  const answers = useQueries({
    queries: askable.map((domain) => ({
      queryKey: ['person', 'details', domain],
      queryFn: () => call<PersonProfile>('person_details', { domain }),
      enabled: !alone && (asks === 'ask' || !!chat || focused || mentioned.length > 0),
      staleTime: 60_000,
      retry: false,
      select: (profile: PersonProfile) => profile.agent_answers,
    })),
  })
  const silent = asks === 'ask' ? askable.filter((_, i) => answers[i].data === false) : []
  const canAsk = !alone && (asks === 'ask' || answers.some((q) => q.data))
  const toggleAgents = (value: 'ask' | 'none') => {
    // What holds already need not be said again.
    setAgents(asks === value || chat?.standing === value ? '' : value)
    focusInput()
  }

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
  const empty = (!content.trim() || (!edit && content.trim() === original.content.trim())) && attached.length === 0 && !(withTitle && title.trim())
  const audienceIncomplete =
    !fixedAudience && ((audience === 'direct' && parseDomains(to).length === 0) || (audience === 'group' && !audienceGroup))

  const draft: Draft = {
    content,
    title,
    withTitle,
    media: attached.flatMap(({ media, alt }) => (media ? [alt === (media.alt ?? '') ? media : { ...media, alt }] : [])),
    quotes,
    asQuote,
    audience,
    to,
    audienceGroup,
    // The group offered first changes with the latest post.
    chosenGroup: (choices && group?.url) ?? '',
    assisted,
    location,
    warning,
    agents,
    collections,
  }
  const unchanged = edit ? JSON.stringify(draft) === JSON.stringify(original) : empty && quotes.length === 0
  useSavedDraft(draftKey, editBase, unchanged ? null : draft)

  const cancel = () => {
    clearDraft(draftKey)
    onCancel?.()
  }

  const reset = () => {
    setContent('')
    setTitle('')
    setWithTitle(false)
    setAttached([])
    setQuotes([])
    setAsQuote(false)
    setAssisted(null)
    setLocation(null)
    setWarning('')
    setAgents('')
    setCollections([])
    if (chat) focusInput()
    else setFocused(false)
  }

  const discard = () => {
    reset()
    setAudience(original.audience)
    setTo(original.to)
    setAudienceGroup(original.audienceGroup)
    setChosenGroup(original.chosenGroup)
    setContent(original.content)
    setAgents(original.agents ?? '')
    setError('')
  }

  const submit = async () => {
    if (busy || uploading || empty || audienceIncomplete) return
    setBusy(true)
    setError('')
    const media = attached.map((a) => a.media?.id).filter(Boolean) as string[]
    const alts = Object.fromEntries(attached.flatMap((a) => (a.media?.id ? [[a.media.id, a.alt]] : [])))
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
          alts,
          quotes: shownQuotes,
          assisted: assisted !== null,
          assisted_by: assisted ?? '',
          location: location ?? {},
          warning,
          agents: asks,
          ...(fixedAudience ? {} : { audience, to: parseDomains(to), audience_group: audienceGroup }),
        })
      } else {
        const refs = [...(replyTo && !asQuote ? [{ rel: 'reply', url: replyTo.url }] : []), ...shownQuotes.map((url) => ({ rel: 'quote', url }))]
        post = await call<Post>('post_create', {
          content,
          title: articleTitle || undefined,
          type: articleTitle ? 'article' : undefined,
          media,
          alts,
          refs: refs.length > 0 ? refs : undefined,
          group: group?.url,
          assisted: assisted !== null || undefined,
          assisted_by: assisted || undefined,
          location: location ?? undefined,
          warning: warning || undefined,
          agents: asks || undefined,
          collections: collections.length > 0 ? collections.map((c) => c.url) : undefined,
          ...(fixedAudience ? {} : { audience, to: parseDomains(to), audience_group: audienceGroup || undefined }),
        })
        reset()
      }
      clearDraft(draftKey)
      await refresh()
      onDone?.(post)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const expanded = focused || !empty || !!edit
  const rows = expanded && !compact && !chat ? 2 : 1
  useEffect(() => {
    const el = textarea.current
    if (!el) return
    el.style.height = 'auto'
    el.style.height = Math.min(el.scrollHeight, chat ? 240 : 480) + 'px'
  }, [content, rows, chat])

  const groupPicker = choices && choices.length > 1 && (
    <span className="relative inline-flex">
      <select
        aria-label={t.composer.pickGroup}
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
  const standing = asks || chat?.standing
  const offersAsking = !chat && !target && canAsk && mentioned.length > 0
  const agentItems = [
    canAsk && { label: t.ask.theirs, icon: <Bot />, checked: standing === 'ask', onSelect: () => toggleAgents('ask') },
    { label: t.ask.none, icon: <BotOff />, checked: standing === 'none', onSelect: () => toggleAgents('none') },
  ]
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
      {!compact && !edit && !chat && <Avatar person={viewer.profile} size={replyTo ? 32 : 40} />}
      <div className="min-w-0 flex-1">
        {replyTo && asQuote && (
          <div className="mb-1 flex items-start gap-1.5 text-[13px] text-muted">
            <QuoteIcon className="mt-[3px] size-3.5 shrink-0" />
            <span>
              {replyTo.visibility === 'restricted'
                ? !replyTo.group && !replyTo.mine
                  ? t.composer.quotingAuthorOnly
                  : t.composer.quotingSameAudience
                : t.composer.quotingInstead}
            </span>
          </div>
        )}
        {withTitle && (
          <input
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            placeholder={t.composer.title}
            maxLength={300}
            className="mb-1 w-full bg-transparent text-lg font-semibold placeholder:text-muted focus-visible:outline-none"
          />
        )}
        <div className="relative">
          <textarea
            ref={textarea}
            value={content}
            rows={rows}
            placeholder={
              placeholder ??
              (replyTo
                ? asQuote
                  ? t.composer.quotePlaceholder
                  : t.composer.replyPlaceholder(displayName(replyTo.author))
                : choices
                  ? t.composer.groupsPlaceholder
                  : group
                    ? t.composer.groupPlaceholder(group.name)
                    : t.composer.placeholder)
            }
            onChange={(event) => {
              setContent(event.target.value)
              // Not the start: an input method selects what it is composing.
              setCaret(event.target.selectionEnd)
              mentions.reopen(event)
            }}
            onSelect={(event) => {
              if (event.currentTarget.selectionEnd === caret) return
              setCaret(event.currentTarget.selectionEnd)
              mentions.close()
            }}
            onFocus={() => setFocused(true)}
            onBlur={mentions.close}
            onPaste={(event) => {
              const files = Array.from(event.clipboardData.files)
              if (files.length) {
                event.preventDefault()
                addFiles(files)
              }
            }}
            onKeyDown={(event) => {
              if (mentions.onKeyDown(event)) return
              if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
                event.preventDefault()
                submit()
              }
            }}
            className={cx(
              'block w-full resize-none bg-transparent text-[16px] leading-relaxed placeholder:text-muted focus-visible:outline-none',
              replyTo && !expanded ? 'rounded-full border border-line px-4 py-1.5' : 'py-1.5',
            )}
            {...mentions.inputProps}
          />
          {mentions.list}
        </div>

        {attached.length > 0 && <Attachments items={attached} onChange={setAttached} onDescribe={setDescribing} />}

        {shownQuotes.length > 0 && (
          <div>
            {shownQuotes.map((url, i) => {
              const q = quoteQueries[i]
              const resolved = q?.data ?? { url }
              const short = isShortQuote(resolved, i > 0)
              const note =
                !q?.isFetching && !resolved.post && !resolved.preview
                  ? resolved.error || (q?.isError ? t.composer.previewFailed : t.composer.noPreview)
                  : undefined
              const warning = !!note && note !== t.composer.noPreview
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
                    aria-label={t.composer.removeQuote}
                    title={t.composer.removeQuote}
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
              <span className="truncate">{t.composer.quoteLink(linkLabel(suggestedLinks[0]))}</span>
            </button>
          </div>
        )}
        {suggestedLinks.length > 1 && (
          <div className="mt-2 flex">
            <Menu
              text
              label={t.composer.quoteFromPost}
              align="start"
              className="h-7 max-w-full gap-1.5 rounded-full border border-line bg-sunken/60 px-2.5 text-[13px] font-normal text-soft hover:border-accent/40 hover:bg-accent-soft hover:text-accent"
              items={suggestedLinks.map((url) => ({ label: linkLabel(url), onSelect: () => addQuote(url) }))}
            >
              <QuoteIcon className="size-3.5 shrink-0" />
              <span className="truncate">{t.composer.quoteALink}</span>
              <ChevronDown className="size-3.5 shrink-0" />
            </Menu>
          </div>
        )}

        {/* Someone who replies wants to talk to the person: there it is among the further options. */}
        {offersAsking && (
          <div className="mt-2 flex">
            <button
              type="button"
              aria-pressed={asks === 'ask'}
              onClick={() => toggleAgents('ask')}
              className={cx(
                'inline-flex h-7 max-w-full items-center gap-1.5 rounded-full border px-2.5 text-[13px] transition-colors',
                asks === 'ask' ? 'border-accent/40 bg-accent-soft text-accent' : 'border-line text-muted hover:bg-sunken hover:text-ink',
              )}
            >
              <Bot className="size-3.5 shrink-0" />
              <span className="truncate">{t.ask.theirs}</span>
              {asks === 'ask' && <Check className="size-3.5 shrink-0" />}
            </button>
          </div>
        )}
        {(asks === 'none' || (asks === 'ask' && !offersAsking)) && (
          <Mark icon={asks === 'none' ? <BotOff /> : <Bot />} onRemove={() => setAgents('')}>
            {asks === 'none' ? t.ask.none : t.ask.theirs}
          </Mark>
        )}
        {silent.length > 0 && <p className="mt-1.5 text-[13px] text-muted">{t.ask.silent(t.common.list(silent))}</p>}
        {warning && (
          <Mark icon={<TriangleAlert />} onEdit={() => setAddingWarning(true)} onRemove={() => setWarning('')}>
            {warningLabel(warning)}
          </Mark>
        )}
        {location && (
          <Mark icon={<MapPin />} onEdit={() => setLocating(true)} onRemove={() => setLocation(null)}>
            {placeName(location)}
          </Mark>
        )}
        {assisted !== null && (
          <Mark icon={<Bot />} onEdit={() => setMarkingAssisted(true)} removeLabel={t.assisted.remove} onRemove={() => setAssisted(null)}>
            {assisted ? t.assisted.by(assisted) : t.assisted.label}
          </Mark>
        )}
        {collections.length > 0 && (
          <Mark icon={<GalleryHorizontalEnd />} onEdit={() => setCollecting(true)} onRemove={() => setCollections([])}>
            {t.common.list(collections.map((c) => c.name))}
          </Mark>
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
            <IconButton label={t.composer.addMedia} onClick={() => fileInput.current?.click()} className="-ml-2 text-accent">
              <ImagePlus className="size-4.5" />
            </IconButton>
            {chat && (
              <Menu
                label={t.ask.whoReplies}
                align="start"
                className={standing === 'ask' ? 'bg-accent-soft text-accent' : 'text-accent'}
                items={agentItems}
              >
                {standing === 'none' ? <BotOff className="size-4.5" /> : <Bot className="size-4.5" />}
              </Menu>
            )}
            {replyTo && !chat ? (
              <IconButton
                label={asQuote ? t.composer.backToReply : t.composer.quoteInstead}
                aria-pressed={asQuote}
                active={asQuote}
                onClick={() => setReplyMode(asQuote ? 'reply' : 'quote')}
              >
                <QuoteIcon className="size-4.5" />
              </IconButton>
            ) : (
              <IconButton label={t.composer.quoteTitle} onClick={() => setAddingQuote(true)}>
                <QuoteIcon className="size-4.5" />
              </IconButton>
            )}
            {!replyTo && (
              <IconButton
                label={withTitle ? t.composer.removeTitle : t.composer.addTitle}
                active={withTitle}
                onClick={() => setWithTitle((v) => !v)}
              >
                <Heading className="size-4.5" />
              </IconButton>
            )}
            <Menu
              label={t.composer.moreOptions}
              align="start"
              className="text-accent"
              items={[
                { label: t.warning.label, icon: <TriangleAlert />, checked: !!warning, onSelect: () => setAddingWarning(true) },
                { label: t.location.label, icon: <MapPin />, checked: !!location, onSelect: () => setLocating(true) },
                ...(chat ? [] : agentItems),
                { label: t.assisted.title, icon: <Bot />, checked: assisted !== null, onSelect: () => setMarkingAssisted(true) },
                !edit && { label: t.collections.addTo, icon: <GalleryHorizontalEnd />, checked: collections.length > 0, onSelect: () => setCollecting(true) },
                // Where there is a Cancel button, it does this.
                !onCancel && !unchanged && !busy && { label: t.composer.clearDraft, icon: <Trash2 />, danger: true, onSelect: discard },
              ]}
            >
              <Ellipsis className="size-4.5" />
            </Menu>

            {fixedAudience ? (
              <span className="ml-1 inline-flex items-center gap-1.5 text-[13px] text-muted">
                {replyTo ? (
                  replyTo.visibility === 'restricted' &&
                  !chat && (
                    <>
                      <Lock className="size-3.5" /> {t.composer.sameAudience}
                    </>
                  )
                ) : choices ? null : (
                  <>
                    <Users className="size-3.5" /> {group?.name ?? edit?.group?.name ?? t.audience.groupField}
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
                <span className="max-w-48 truncate">
                  {audience === 'group' && audienceGroupName
                    ? t.audience.membersOf(audienceGroupName)
                    : audience === 'direct' && parseDomains(to).length > 0
                      ? t.audience.onlyDirect(parseDomains(to))
                      : t.audience[audience]}
                </span>
              </button>
            )}

            <div className="ml-auto flex items-center gap-2">
              {groupPicker}
              {onCancel && (
                <Button size="sm" variant="ghost" onClick={cancel}>
                  {t.common.cancel}
                </Button>
              )}
              <Button size="sm" variant="primary" busy={busy} disabled={empty || uploading || audienceIncomplete} onClick={submit}>
                {edit ? t.common.save : chat ? t.chat.send : replyTo && !asQuote ? t.composer.reply : t.composer.post}
              </Button>
            </div>
          </div>
        )}
      </div>
      {!expanded && !compact && (
        <div className="flex shrink-0 items-center gap-2">
          {groupPicker && <span className="flex max-sm:hidden">{groupPicker}</span>}
          <Button variant="primary" onClick={() => textarea.current?.focus()}>
            {chat ? t.chat.send : replyTo ? t.composer.reply : t.composer.post}
          </Button>
        </div>
      )}

      <Dialog open={picking} onClose={() => setPicking(false)} title={t.audience.title}>
        <Choices<AudienceKind>
          name="audience"
          value={audience}
          onChange={setAudience}
          options={[
            { value: 'public', label: t.audience.public, hint: t.audience.publicHint },
            { value: 'following', label: t.audience.following, hint: t.audience.followingHint },
            { value: 'direct', label: t.audience.direct, hint: t.audience.directHint },
            { value: 'group', label: t.audience.group, hint: t.audience.groupHint },
            { value: 'self', label: t.audience.self, hint: t.audience.selfHint },
          ]}
        />
        {audience === 'direct' && (
          <div className="mt-4">
            <DomainInput label={t.audience.domains} hint={t.audience.domainsHint} placeholder="alice.example, bob.example" autoFocus several value={to} onChange={setTo} />
          </div>
        )}
        {audience === 'group' && (
          <div className="mt-4">
            {groups.isLoading ? (
              <Spinner />
            ) : joined.length === 0 ? (
              <p className="text-sm text-muted">{t.audience.noGroups}</p>
            ) : (
              <Field label={t.audience.groupField}>
                <select
                  value={audienceGroup}
                  onChange={(event) => setAudienceGroup(event.target.value)}
                  className="w-full rounded-xl border border-line bg-surface px-3 py-2 text-[15px]"
                >
                  <option value="">{t.audience.chooseGroup}</option>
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
            {t.common.done}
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
      {addingWarning && (
        <WarningDialog
          value={warning}
          onClose={() => setAddingWarning(false)}
          onSave={(text) => {
            setAddingWarning(false)
            setWarning(text)
          }}
        />
      )}
      {locating && (
        <LocationDialog
          value={location}
          onClose={() => setLocating(false)}
          onSave={(place) => {
            setLocating(false)
            setLocation(place)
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
      {collecting && (
        <CollectionPicker
          chosen={(c) => collections.some((other) => other.url === c.url)}
          onToggle={(c, on) => setCollections((list) => (on ? [...list, { url: c.url, name: c.name }] : list.filter((other) => other.url !== c.url)))}
          onClose={() => setCollecting(false)}
        />
      )}
      {describing && (
        <DescribeDialog
          item={describing}
          onClose={() => setDescribing(null)}
          onSave={(alt) => {
            setAttached((list) => list.map((a) => (a.key === describing.key ? { ...a, alt } : a)))
            setDescribing(null)
          }}
        />
      )}
    </div>
  )
}

// Something set in a dialog, below the text: opens the dialog again, or is removed.
function Mark({ icon, removeLabel = t.common.remove, onEdit, onRemove, children }: { icon: ReactNode; removeLabel?: string; onEdit?: () => void; onRemove: () => void; children: ReactNode }) {
  return (
    <div className="mt-2 flex">
      <span className="inline-flex max-w-full items-center gap-1 rounded-full bg-sunken py-0.5 pr-0.5 pl-2.5 text-[13px] text-muted">
        <button type="button" onClick={onEdit} disabled={!onEdit} className="inline-flex min-w-0 items-center gap-1.5 enabled:hover:text-ink [&_svg]:size-3.5 [&_svg]:shrink-0">
          {icon}
          <span className="truncate">{children}</span>
        </button>
        <button
          type="button"
          aria-label={removeLabel}
          title={removeLabel}
          onClick={onRemove}
          className="flex size-6 shrink-0 items-center justify-center rounded-full hover:bg-line hover:text-ink"
        >
          <X className="size-3.5" />
        </button>
      </span>
    </div>
  )
}

function WarningDialog({ value, onClose, onSave }: { value: string; onClose: () => void; onSave: (warning: string) => void }) {
  const defined = warnings.find((w) => w === value)
  const [choice, setChoice] = useState<Warning | 'custom'>(value && !defined ? 'custom' : (defined ?? 'sensitive'))
  const [words, setWords] = useState(defined ? '' : value)
  const warning = choice === 'custom' ? words.trim() : choice
  const save = () => warning && onSave(warning)
  return (
    <Dialog open onClose={onClose} title={t.warning.label}>
      <p className="mb-4 text-sm text-soft">{t.warning.hint}</p>
      <Choices<Warning | 'custom'>
        name="warning"
        value={choice}
        onChange={setChoice}
        options={[...warnings.map((w) => ({ value: w, label: warningLabel(w) })), { value: 'custom', label: t.warning.custom }]}
      />
      {choice === 'custom' && (
        <div className="mt-4">
          <Field label={t.warning.words}>
            <Input
              value={words}
              onChange={(event) => setWords(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
                  event.preventDefault()
                  save()
                }
              }}
              maxLength={100}
              autoFocus
            />
          </Field>
        </div>
      )}
      <div className="mt-5 flex gap-2">
        {value && (
          <Button variant="ghost" onClick={() => onSave('')}>
            {t.common.remove}
          </Button>
        )}
        <span className="flex-1" />
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" disabled={!warning} onClick={save}>
          {t.common.done}
        </Button>
      </div>
    </Dialog>
  )
}

function LocationDialog({ value, onClose, onSave }: { value: PostLocation | null; onClose: () => void; onSave: (location: PostLocation | null) => void }) {
  const [label, setLabel] = useState(value?.label ?? '')
  const [position, setPosition] = useState(value?.latitude !== undefined && value.longitude !== undefined ? { latitude: value.latitude, longitude: value.longitude } : null)
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState('')
  const typed = label.trim()
  const save = () => (typed || position) && onSave({ label: typed || undefined, ...position })
  const locate = () => {
    setAsking(true)
    setError('')
    // To about 100 metres, so as not to give away the very house.
    const round = (degrees: number) => Math.round(degrees * 1000) / 1000
    navigator.geolocation.getCurrentPosition(
      ({ coords }) => {
        setPosition({ latitude: round(coords.latitude), longitude: round(coords.longitude) })
        setAsking(false)
      },
      () => {
        setError(t.location.unavailable)
        setAsking(false)
      },
      { timeout: 15_000, maximumAge: 60_000 },
    )
  }
  return (
    <Dialog open onClose={onClose} title={t.location.label}>
      <Field label={t.location.label} hint={t.location.hint}>
        <Input
          value={label}
          onChange={(event) => setLabel(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && !event.nativeEvent.isComposing) {
              event.preventDefault()
              save()
            }
          }}
          maxLength={100}
          autoFocus
        />
      </Field>
      <div className="mt-4 flex">
        {position ? (
          <span className="inline-flex items-center gap-1 rounded-full bg-sunken py-0.5 pr-0.5 pl-2.5 text-[13px] text-soft tabular-nums">
            <MapPin className="size-3.5 shrink-0" />
            {position.latitude}, {position.longitude}
            <button
              type="button"
              aria-label={t.common.remove}
              title={t.common.remove}
              onClick={() => setPosition(null)}
              className="flex size-6 shrink-0 items-center justify-center rounded-full hover:bg-line hover:text-ink"
            >
              <X className="size-3.5" />
            </button>
          </span>
        ) : (
          <Button size="sm" busy={asking} onClick={locate}>
            <LocateFixed className="size-3.5" />
            {t.location.current}
          </Button>
        )}
      </div>
      <p className="mt-1.5 text-[13px] text-muted">{t.location.currentHint}</p>
      <ErrorNote className="mt-2">{error}</ErrorNote>
      <div className="mt-5 flex gap-2">
        {value && (
          <Button variant="ghost" onClick={() => onSave(null)}>
            {t.common.remove}
          </Button>
        )}
        <span className="flex-1" />
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" disabled={!typed && !position} onClick={save}>
          {t.common.done}
        </Button>
      </div>
    </Dialog>
  )
}

function QuoteDialog({ onClose, onAdd }: { onClose: () => void; onAdd: (url: string) => void }) {
  const [url, setUrl] = useState('')
  const [error, setError] = useState('')
  const add = () => {
    const normalized = normalizeURL(url)
    if (!normalized) {
      setError(t.composer.addressInvalid)
      return
    }
    onAdd(normalized)
  }
  return (
    <Dialog open onClose={onClose} title={t.composer.quoteTitle}>
      <p className="mb-4 text-sm text-soft">{t.composer.quoteHint}</p>
      <Field label={t.composer.address}>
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
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" disabled={!url.trim()} onClick={add}>
          {t.composer.addQuote}
        </Button>
      </div>
    </Dialog>
  )
}

function DescribeDialog({ item, onClose, onSave }: { item: Attached; onClose: () => void; onSave: (alt: string) => void }) {
  const [alt, setAlt] = useState(item.alt)
  return (
    <Dialog open onClose={onClose} title={t.composer.describeTitle}>
      {item.preview && <img src={item.preview} alt="" className="mb-4 max-h-56 w-full rounded-xl object-contain" />}
      <Field label={t.composer.description} hint={t.composer.descriptionHint}>
        <textarea
          value={alt}
          onChange={(event) => setAlt(event.target.value)}
          rows={3}
          maxLength={1000}
          autoFocus
          className={cx(fieldText, 'w-full resize-none rounded-xl border border-line bg-surface px-3.5 py-2 focus:border-accent focus-visible:outline-none')}
        />
      </Field>
      <div className="mt-5 flex justify-end gap-2">
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" onClick={() => onSave(alt.trim())}>
          {t.common.save}
        </Button>
      </div>
    </Dialog>
  )
}

function AssistedDialog({ value, onClose, onSave }: { value: string | null; onClose: () => void; onSave: (name: string | null) => void }) {
  const [name, setName] = useState(value ?? localStorage.getItem(assistedByKey) ?? '')
  const save = () => onSave(name.trim().replace(/\s+/g, ' '))
  return (
    <Dialog open onClose={onClose} title={t.assisted.title}>
      <p className="mb-4 text-sm text-soft">{t.assisted.hint}</p>
      <Field label={t.assisted.name} hint={t.assisted.optional}>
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
            {t.assisted.remove}
          </Button>
        )}
        <span className="flex-1" />
        <Button onClick={onClose}>{t.common.cancel}</Button>
        <Button variant="primary" onClick={save}>
          {value === null ? t.assisted.add : t.common.save}
        </Button>
      </div>
    </Dialog>
  )
}
