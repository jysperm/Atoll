import { useState, type ReactNode } from 'react'
import { ExternalLink, Play } from 'lucide-react'
import { cx, displayName, headline, headlineText, hostOf, ownPicture, pictureOf, plainText, previewText, quotePicture, shortURL, timeAgo, warningLabel, warningNote, type TextPart } from '../lib/format'
import { t } from '../lib/i18n'
import { PostLink, useContentLinks } from '../lib/side'
import type { CollectionLayout, Media, Person, Post, Quote } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Slot } from './Arrange'
import { Lightbox } from './Media'
import { PostCard } from './PostCard'
import { Avatar } from './ui'
import { blurredPicture, blurredThumbnail } from './Veil'

// CollectionPosts shows the posts of a collection in its layout.
export function CollectionPosts({ posts, layout }: { posts: Post[]; layout: CollectionLayout }) {
  switch (layout) {
    case 'photos':
      return <PhotoWall posts={posts} />
    case 'cards':
      return (
        <div className="grid grid-cols-2 gap-2.5 p-3 sm:gap-3 sm:p-4">
          {posts.map((post) => (
            <Slot key={post.url} post={post} className="min-w-0 rounded-2xl" removeClassName="-top-1.5 -right-1.5">
              <Card post={post} />
            </Slot>
          ))}
        </div>
      )
    default:
      return posts.map((post) => (
        <Slot key={post.url} post={post}>
          {layout === 'timeline' ? <PostCard post={post} /> : <Row post={post} />}
        </Slot>
      ))
  }
}

function Picture({ src, className, blurred }: { src: string; className: string; blurred?: string | false }) {
  const [broken, setBroken] = useState(false)
  if (broken) return null
  if (blurred) {
    return (
      <span className={cx('block overflow-hidden bg-sunken', className)}>
        <img src={src} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setBroken(true)} className={cx('size-full object-cover', blurred)} />
      </span>
    )
  }
  return <img src={src} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setBroken(true)} className={cx('bg-sunken object-cover', className)} />
}

// The links in a text, which lies in a card that is a link itself: PostLink
// covers the whole card, and these are above it.
function Excerpt({ parts, className }: { parts: TextPart[]; className?: string }) {
  const openLink = useContentLinks()
  return (
    <span className={className} onClick={openLink}>
      {parts.map((part, i) =>
        part.href ? (
          <a
            key={i}
            href={part.href}
            data-atoll={part.atoll}
            target="_blank"
            rel="noopener noreferrer nofollow"
            className="pointer-events-auto relative z-[1] text-accent hover:underline"
          >
            {part.text.startsWith('http') ? shortURL(part.text) : part.text}
          </a>
        ) : (
          part.text
        ),
      )}
    </span>
  )
}

// A link to what is quoted, which lies in a card that is a link itself.
function QuoteLink({ quote: { url, post }, className, children }: { quote: Quote; className: string; children: ReactNode }) {
  const viewer = useViewer()
  const frame = cx('pointer-events-auto relative z-[1]', className)
  if (post && !post.deleted && (viewer.owner || post.mine)) {
    return (
      <PostLink url={post.url} className={frame}>
        {children}
      </PostLink>
    )
  }
  return (
    <a href={url} target="_blank" rel="noopener noreferrer nofollow" className={frame}>
      {children}
    </a>
  )
}

// Who or which site a quote is from, and what it says. There is nothing more to
// say about one that is deleted or could not be loaded.
function quoted({ url, post, preview }: Quote): { from: string; author?: Person; title?: string; text?: string } {
  if (post?.deleted) return { from: t.post.quoteDeleted }
  if (post) return { from: displayName(post.author), author: post.author, title: post.title, text: post.warning ? warningNote(post.warning) : post.title ? plainText(post) : previewText(post) }
  if (preview) return { from: preview.site || hostOf(url), title: preview.title, text: preview.description }
  return { from: shortURL(url) }
}

function QuoteSource({ quotes, line, className }: { quotes: Quote[]; line?: boolean; className?: string }) {
  const { from, author, title, text } = quoted(quotes[0])
  return (
    <span className={cx('flex min-w-0 items-center gap-1.5 text-[13px] leading-5 text-muted', className)}>
      {author ? <Avatar person={author} size={16} /> : <ExternalLink className="size-3.5 shrink-0" />}
      <span className="min-w-0 truncate">
        <span className="font-medium text-soft">{from}</span>
        {line && (title || text) && ` ${title || text}`}
      </span>
      {quotes.length > 1 && <span className="shrink-0">+{quotes.length - 1}</span>}
    </span>
  )
}

// A quote as a strip below the words of its post.
function QuoteStrip({ quotes, className }: { quotes: Quote[]; className?: string }) {
  const { title, text } = quoted(quotes[0])
  const picture = quotePicture(quotes[0])
  return (
    <QuoteLink quote={quotes[0]} className={cx('flex min-h-9 items-stretch overflow-hidden rounded-xl border border-line bg-surface transition-colors hover:bg-sunken', className)}>
      <span className="flex min-w-0 flex-1 flex-col justify-center px-3 py-1.5">
        <QuoteSource quotes={quotes} />
        {(title || text) && <span className={cx('truncate text-[14px] leading-5', title ? 'font-medium' : 'text-soft')}>{title || text}</span>}
      </span>
      {picture && <Picture src={picture} className="w-20 shrink-0 self-stretch border-l border-line [contain:size]" />}
    </QuoteLink>
  )
}

// A quote in the place of the picture of a card: its own picture, or else its words.
function QuotePanel({ quotes, brief, className }: { quotes: Quote[]; brief?: boolean; className: string }) {
  const [broken, setBroken] = useState(false)
  const { title, text } = quoted(quotes[0])
  const picture = quotePicture(quotes[0])
  return (
    <QuoteLink quote={quotes[0]} className={cx('flex flex-col overflow-hidden border-b border-line bg-sunken/70 transition-colors hover:bg-sunken', className)}>
      {picture && !broken ? (
        <>
          <img src={picture} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setBroken(true)} className="min-h-0 w-full flex-1 object-cover" />
          <QuoteSource quotes={quotes} line={!brief} className="shrink-0 border-t border-line px-3 py-1 sm:px-3.5" />
        </>
      ) : (
        <span className="flex min-h-0 flex-1 flex-col px-3 pt-2.5 pb-2 [overflow-wrap:anywhere] sm:px-3.5">
          <QuoteSource quotes={quotes} className="shrink-0" />
          {title && <span className="mt-1 line-clamp-2 shrink-0 text-[13.5px] leading-5 font-medium">{title}</span>}
          <WholeLines className="mt-1">{text}</WholeLines>
        </span>
      )}
    </QuoteLink>
  )
}

// As many whole lines as there is room for, which can be none.
function WholeLines({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <span className={cx('block min-h-0 flex-1 [container-type:size]', className)}>
      <span className="block max-h-[round(down,100cqh,1.25rem)] overflow-hidden text-[13.5px] leading-5 text-soft">{children}</span>
    </span>
  )
}

// For what a post with a warning says, to be seen but not read.
const blurredWords = 'blur-[6px] select-none'

function Cover({ post }: { post: Post }) {
  return <PostLink url={post.url} className="absolute inset-0 rounded-[inherit]" label={headlineText(post) || t.collections.viewPost} />
}

function Row({ post }: { post: Post }) {
  const { title, text, borrowed } = headline(post)
  const picture = ownPicture({ media: post.media })
  const quotes = (!post.warning && post.quotes) || []
  return (
    <div className="relative border-b border-line transition-colors hover:bg-sunken/60">
      <Cover post={post} />
      <div className={cx('pointer-events-none relative flex gap-4 px-4 py-3.5', !picture && 'group-[.arranging]/slot:pr-11')}>
        <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
          {/* Borrowed words are in the quote. */}
          {!borrowed && title.length > 0 && <Excerpt parts={title} className="line-clamp-2 leading-snug font-semibold" />}
          {!borrowed && text.length > 0 && <Excerpt parts={text} className={cx('text-[14px] text-soft', title.length ? 'mt-0.5 line-clamp-2' : 'line-clamp-3')} />}
          {post.warning && (
            <span inert className={cx('mt-0.5 line-clamp-2 text-[14px] text-soft', blurredWords)}>
              {plainText(post)}
            </span>
          )}
          {quotes.length > 0 && <QuoteStrip quotes={quotes} className={borrowed ? 'mb-1.5' : 'my-2'} />}
          <time dateTime={post.published_at} className="mt-1 block text-[13px] text-muted">
            {timeAgo(post.published_at)}
          </time>
        </div>
        {picture && <Picture src={picture} blurred={!!post.warning && blurredThumbnail} className="h-20 w-26 shrink-0 rounded-xl border border-line" />}
      </div>
    </div>
  )
}

// All cards are equally high, and cut what does not fit.
function Card({ post }: { post: Post }) {
  const { title, text, borrowed } = headline(post)
  const picture = ownPicture({ media: post.media })
  const quotes = (!post.warning && post.quotes) || []
  const said = quotes.length > 0 ? quoted(quotes[0]) : undefined
  const panel = !picture && !!(said?.title || said?.text)
  // With nothing but the words of a quote to show, they get the room of both.
  const filled = panel && borrowed && !quotePicture(quotes[0])
  const top = 'h-26 shrink-0 sm:h-34'
  return (
    <div className="relative h-56 overflow-hidden rounded-2xl border border-line transition-colors hover:bg-sunken/60 sm:h-62">
      <Cover post={post} />
      <div className="pointer-events-none relative flex h-full flex-col">
        {picture && <Picture src={picture} blurred={!!post.warning && blurredPicture} className={cx('w-full border-b border-line', top)} />}
        {panel && <QuotePanel quotes={quotes} brief={borrowed} className={filled ? 'min-h-0 flex-1' : top} />}
        <div className={cx('flex min-h-0 flex-col px-3 pt-2.5 pb-2 [overflow-wrap:anywhere] sm:px-3.5', !filled && 'flex-1')}>
          {!filled && (
            <>
              {title.length > 0 && (
                <Excerpt parts={title} className={cx('shrink-0 text-[14.5px] leading-snug font-semibold', picture || panel ? 'line-clamp-2' : 'line-clamp-3')} />
              )}
              {post.warning && <Excerpt parts={text} className="mt-1 line-clamp-2 shrink-0 text-[13.5px] leading-5 text-soft" />}
              <WholeLines className={post.warning ? blurredWords : 'mt-1'}>
                {post.warning ? <span inert>{plainText(post)}</span> : <Excerpt parts={text} />}
              </WholeLines>
              {!panel && quotes.length > 0 && (
                <QuoteLink quote={quotes[0]} className="mt-1 shrink-0 hover:underline">
                  <QuoteSource quotes={quotes} line={!borrowed} />
                </QuoteLink>
              )}
            </>
          )}
          <time dateTime={post.published_at} className={cx('shrink-0 text-[12.5px] text-muted', !filled && 'mt-1')}>
            {timeAgo(post.published_at)}
          </time>
        </div>
      </div>
    </div>
  )
}

interface Tile {
  post: Post
  part: number
  parts: number
  media?: Media
}

// PhotoWall fills rows of equal width with every picture in its own
// proportions, as far as they are not extreme. Posts without any get a tile
// with their words, or with the picture of what they quote, so that nothing is
// missing.
function PhotoWall({ posts }: { posts: Post[] }) {
  const [open, setOpen] = useState<number | null>(null)
  const tiles = posts.flatMap((post): Tile[] => {
    const visual = (post.media ?? []).filter((m) => /^(image|video)\//.test(m.mime))
    return visual.length ? visual.map((media, part) => ({ post, part, parts: visual.length, media })) : [{ post, part: 0, parts: 1 }]
  })
  const images = tiles.filter((tile) => !tile.post.warning && tile.media?.mime.startsWith('image/'))
  return (
    <div className="flex flex-wrap gap-1 p-1 [--row:7.5rem] sm:[--row:11rem]">
      {tiles.map((tile) => (
        <WallTile key={`${tile.part} ${tile.post.url}`} tile={tile} onOpen={() => setOpen(images.indexOf(tile))} />
      ))}
      {/* Takes up what is left of the last row, which would otherwise be stretched. */}
      <span className="h-0 grow-[1000]" aria-hidden />
      {open !== null && (
        <Lightbox images={images.map(({ post, media }) => ({ media: media!, post: post.url }))} start={open} onClose={() => setOpen(null)} />
      )}
    </div>
  )
}

function TileLabel({ post }: { post: Post }) {
  return (
    <span className="absolute inset-0 flex items-center justify-center p-1">
      <span className="line-clamp-3 rounded-2xl bg-surface/90 px-2 py-1 text-center text-[13px] leading-[18px] text-soft [overflow-wrap:anywhere]">
        {post.title || warningLabel(post.warning ?? '')}
      </span>
    </span>
  )
}

function WordsTile({ post }: { post: Post }) {
  const [broken, setBroken] = useState(false)
  const picture = pictureOf(post)
  if (picture && !broken) {
    return (
      <PostLink url={post.url} className="absolute inset-0">
        <img src={picture} alt="" loading="lazy" draggable={false} referrerPolicy="no-referrer" onError={() => setBroken(true)} className="size-full object-cover" />
        <span className="absolute inset-x-0 bottom-0 bg-linear-to-t from-black/85 via-black/60 to-transparent px-2.5 pt-8 pb-2 text-[13px] leading-[18px] text-white">
          <span className="line-clamp-2 [overflow-wrap:anywhere]">{headlineText(post)}</span>
        </span>
      </PostLink>
    )
  }
  if (post.warning) {
    return (
      <PostLink url={post.url} className="absolute inset-0 flex flex-col p-3 [overflow-wrap:anywhere]">
        <WholeLines className={blurredWords}>
          <span inert>{plainText(post)}</span>
        </WholeLines>
        <TileLabel post={post} />
      </PostLink>
    )
  }
  return (
    <PostLink url={post.url} className="absolute inset-0 flex flex-col p-3 [overflow-wrap:anywhere]">
      <WholeLines>{previewText(post) || headlineText(post)}</WholeLines>
    </PostLink>
  )
}

function WallTile({ tile: { post, part, parts, media }, onOpen }: { tile: Tile; onOpen: () => void }) {
  // Not every instance says how large its images are.
  const [found, setFound] = useState(0)
  const known = media?.width && media.height ? media.width / media.height : found
  const ratio = Math.min(3, Math.max(0.55, known || (media ? 1 : 1.25)))
  const style = { flex: `${ratio} 1 calc(var(--row) * ${ratio})`, aspectRatio: ratio, maxWidth: `calc(var(--row) * ${ratio} * 1.8)` }
  return (
    <Slot post={post} part={part} parts={parts} style={style} className="min-w-0 overflow-hidden rounded-md bg-sunken">
      {!media ? (
        <WordsTile post={post} />
      ) : post.warning ? (
        <PostLink url={post.url} className="absolute inset-0">
          {media.mime.startsWith('image/') && <img src={media.thumbnail ?? media.url} alt="" loading="lazy" draggable={false} className={cx('absolute inset-0 size-full object-cover', blurredPicture)} />}
          <TileLabel post={post} />
        </PostLink>
      ) : media.mime.startsWith('video/') ? (
        <PostLink url={post.url} className="absolute inset-0">
          <video
            src={media.url}
            preload="metadata"
            muted
            playsInline
            onLoadedMetadata={(event) => setFound(event.currentTarget.videoWidth / event.currentTarget.videoHeight)}
            className="size-full object-cover"
          />
          <Play className="absolute inset-0 m-auto size-9 rounded-full bg-black/55 p-2 text-white" fill="currentColor" aria-label={t.post.video} />
        </PostLink>
      ) : (
        <button type="button" onClick={onOpen} className="absolute inset-0" aria-label={media.alt || t.post.image}>
          <img
            src={media.thumbnail ?? media.url}
            alt={media.alt ?? ''}
            loading="lazy"
            draggable={false}
            onLoad={(event) => !known && setFound(event.currentTarget.naturalWidth / event.currentTarget.naturalHeight)}
            className="absolute inset-0 size-full object-cover"
          />
        </button>
      )}
    </Slot>
  )
}
