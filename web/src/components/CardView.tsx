import { useState } from 'react'
import { ChevronDown, Files, Layers, Newspaper, X } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, plural } from '../lib/format'
import type { Card } from '../lib/types'
import { PostCard } from './PostCard'
import { Avatar, IconButton, useToast } from './ui'

// A card is several posts an agent merged into one timeline entry. The three
// styles differ in how much of the posts themselves stays in view.
export function CardView({ card }: { card: Card }) {
  const refresh = useRefresh()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const posts = card.posts
  if (posts.length === 0) return null

  const authors = [...new Map(posts.map((p) => [p.author.domain, p.author])).values()]
  const Icon = card.style === 'duplicates' ? Files : card.style === 'digest' ? Newspaper : Layers

  const dissolve = async () => {
    try {
      await call('curation_card_delete', { id: card.id })
      await refresh('timeline')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  // duplicates shows the first post and collapses the rest; digest shows the
  // summary and collapses all of them; stack shows everything.
  const lead = card.style === 'duplicates' ? posts.slice(0, 1) : card.style === 'stack' ? posts : []
  const rest = card.style === 'duplicates' ? posts.slice(1) : card.style === 'digest' ? posts : []
  const restAuthors = [...new Map(rest.map((p) => [p.author.domain, p.author])).values()]

  return (
    <section className="border-b border-line bg-sunken/45">
      <header className="flex items-start gap-3 px-4 pt-3.5 pb-1">
        <span className="mt-0.5 flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
          <Icon className="size-5" strokeWidth={1.8} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="font-semibold leading-snug">
            {card.title || (card.style === 'duplicates' ? 'Posted by several people' : card.style === 'digest' ? 'Digest' : 'Related posts')}
          </div>
          <div className="mt-0.5 flex items-center gap-2 text-[13px] text-muted">
            <span className="flex -space-x-1.5">
              {authors.slice(0, 5).map((author) => (
                <Avatar key={author.domain} person={author} size={18} className="ring-2 ring-surface" />
              ))}
            </span>
            {plural(posts.length, 'post')} from {authors.length === 1 ? displayName(authors[0]) : plural(authors.length, 'person', 'people')} · grouped by your agent
          </div>
        </div>
        <IconButton label="Ungroup these posts" onClick={dissolve} className="-mt-1 -mr-2">
          <X className="size-4" />
        </IconButton>
      </header>

      {card.summary && <p className="px-4 pt-2 pb-1 pl-17 text-[15px] leading-relaxed text-soft">{card.summary}</p>}

      <div className="mx-4 mt-2.5 mb-3.5 overflow-hidden rounded-2xl border border-line bg-surface">
        {lead.map((post, i) => (
          <div key={post.id} className={cx(i > 0 && 'border-t border-line')}>
            <PostCard post={post} variant="nested" curated />
          </div>
        ))}
        {rest.length > 0 && (
          <>
            <button
              type="button"
              onClick={() => setOpen((v) => !v)}
              aria-expanded={open}
              className={cx('flex w-full items-center gap-2 px-4 py-2.5 text-left text-[13px] text-muted transition-colors hover:bg-sunken', lead.length > 0 && 'border-t border-line')}
            >
              <ChevronDown className={cx('size-4 transition-transform', open && 'rotate-180')} />
              {card.style === 'duplicates'
                ? `Also posted by ${restAuthors.slice(0, 3).map(displayName).join(', ')}${restAuthors.length > 3 ? ` and ${restAuthors.length - 3} more` : ''}`
                : `${open ? 'Hide' : 'Show'} the ${plural(rest.length, 'post')} this is drawn from`}
            </button>
            {open &&
              rest.map((post) => (
                <div key={post.id} className="border-t border-line">
                  <PostCard post={post} variant="nested" curated />
                </div>
              ))}
          </>
        )}
      </div>
    </section>
  )
}
