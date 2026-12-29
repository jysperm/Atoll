import type { ReactNode } from 'react'
import { ExternalLink, Quote as QuoteIcon } from 'lucide-react'
import { cx, displayName, plainText, previewText, shortURL, timeAgo, translated } from '../lib/format'
import { t } from '../lib/i18n'
import { PostLink } from '../lib/side'
import type { Quote } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { LinkCard } from './LinkCard'
import { DomainBesideName } from './PersonAnchor'
import { Avatar } from './ui'
import { Veil } from './Veil'

// Renders the quotes of a post: the first as a full card (Atoll post or page
// preview), and any additional ones as compact two-line cards without images.
export function QuoteList({ quotes }: { quotes: Quote[] }) {
  if (quotes.length === 0) return null
  return (
    <div>
      {quotes.map((quote, i) => (
        <div key={quote.url} className={i === 0 ? 'mt-2.5' : 'mt-1.5'}>
          <QuoteCard quote={quote} compact={i > 0} />
        </div>
      ))}
    </div>
  )
}

export function isShortQuote(quote: Quote, compact: boolean): boolean {
  return compact || (!quote.preview && (!quote.post || !!quote.post.deleted))
}

export function QuoteCard({
  quote,
  compact = false,
  interactive = true,
  paddedRight = false,
  note,
  warning = false,
}: {
  quote: Quote
  compact?: boolean
  interactive?: boolean
  paddedRight?: boolean
  note?: string
  warning?: boolean
}) {
  const viewer = useViewer()
  const post = quote.post && translated(quote.post)
  const preview = quote.preview

  if (compact) {
    return <CompactQuote quote={quote} interactive={interactive} paddedRight={paddedRight} note={note} warning={warning} />
  }

  if (post && !post.deleted) {
    const image = post.media?.find((m) => m.mime.startsWith('image/'))
    const text = plainText(post)
    const words = text && <div className="line-clamp-6 text-[14.5px] text-soft">{text}</div>
    const picture = image && <img src={image.thumbnail ?? image.url} alt={image.alt ?? ''} loading="lazy" className="max-h-72 w-full border-t border-line object-cover" />
    const inner = (
      <>
        <div className="px-3.5 py-2.5">
          <div className={cx('flex items-center gap-2 text-[14px]', paddedRight && 'pr-7')}>
            <Avatar person={post.author} size={20} />
            <span className="truncate font-semibold">{displayName(post.author)}</span>
            <DomainBesideName domain={post.author.domain} />
            <span className="shrink-0 text-muted">· {timeAgo(post.published_at)}</span>
          </div>
          {post.title && <div className="mt-1 font-semibold">{post.title}</div>}
          {!post.warning && words && <div className="mt-1">{words}</div>}
        </div>
        {post.warning ? (
          <Veil warning={post.warning} className={picture ? 'overflow-hidden' : 'mb-2'}>
            {words && <div className={cx('px-3.5', picture && 'pb-2.5')}>{words}</div>}
            {picture && <div className="overflow-hidden">{picture}</div>}
          </Veil>
        ) : (
          picture
        )}
      </>
    )
    const className = cx('block overflow-hidden rounded-2xl border border-line', interactive && 'transition-colors hover:bg-sunken/60')
    return (
      <QuoteWrapper url={post.url} inApp={viewer.owner || post.mine} interactive={interactive} className={className}>
        {inner}
      </QuoteWrapper>
    )
  }

  if (preview) {
    return <LinkCard preview={preview} interactive={interactive} paddedRight={paddedRight} />
  }

  const label = post?.deleted ? t.post.quoteDeleted : shortURL(quote.url)
  const className = cx(
    'flex items-center gap-2.5 rounded-2xl border border-line px-3.5 py-2.5 text-sm text-soft',
    paddedRight && 'pr-10',
    interactive && 'transition-colors hover:bg-sunken',
  )
  return (
    <QuoteWrapper url={quote.url} inApp={false} interactive={interactive} className={className}>
      <ExternalLink className="size-4 shrink-0 text-muted" />
      <div className="min-w-0 flex-1">
        <div className="truncate leading-snug">{label}</div>
        {note && <div className={cx('truncate text-[12.5px] leading-snug', warning ? 'text-warn' : 'text-muted')}>{note}</div>}
      </div>
    </QuoteWrapper>
  )
}

// Compact two-line card for secondary quotes: title and link only, no image.
function CompactQuote({ quote, interactive, paddedRight, note, warning }: { quote: Quote; interactive: boolean; paddedRight: boolean; note?: string; warning?: boolean }) {
  const viewer = useViewer()
  const post = quote.post
  const preview = quote.preview

  let title: string
  let sub: string | undefined
  let inApp = false
  let icon: ReactNode = <ExternalLink className="size-4 shrink-0 text-muted" />

  if (post && !post.deleted) {
    title = previewText(post) || shortURL(post.url)
    sub = `${displayName(post.author)} · ${shortURL(post.url)}`
    inApp = viewer.owner || post.mine
    icon = <QuoteIcon className="size-4 shrink-0 text-muted" />
  } else if (preview) {
    title = preview.title
    sub = shortURL(quote.url)
  } else if (post?.deleted) {
    title = t.post.quoteDeleted
    sub = shortURL(quote.url)
  } else {
    title = shortURL(quote.url)
    sub = note
  }

  const className = cx(
    'flex items-center gap-2.5 rounded-xl border border-line px-3 py-2',
    paddedRight && 'pr-10',
    interactive && 'transition-colors hover:bg-sunken/60',
  )
  return (
    <QuoteWrapper url={post?.url ?? quote.url} inApp={inApp} interactive={interactive} className={className}>
      {icon}
      <div className="min-w-0 flex-1">
        <div className={cx('truncate text-[14px] leading-snug', post?.deleted || (!post && !preview) ? 'text-soft' : 'font-medium text-ink')}>{title}</div>
        {sub && <div className={cx('truncate text-[12.5px] leading-snug', warning && !post && !preview ? 'text-warn' : 'text-muted')}>{sub}</div>}
      </div>
    </QuoteWrapper>
  )
}

function QuoteWrapper({
  url,
  inApp,
  interactive,
  className,
  children,
}: {
  url: string
  inApp: boolean
  interactive: boolean
  className: string
  children: ReactNode
}) {
  if (!interactive) {
    return <div className={className}>{children}</div>
  }
  if (inApp) {
    return (
      <PostLink url={url} data-stop className={className}>
        {children}
      </PostLink>
    )
  }
  return (
    <a href={url} target="_blank" rel="noopener noreferrer nofollow" data-stop className={className}>
      {children}
    </a>
  )
}
