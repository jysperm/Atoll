import { useState } from 'react'
import { ChevronDown, Layers, X } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, plural } from '../lib/format'
import type { Card, Person } from '../lib/types'
import { PostCard } from './PostCard'
import { Avatar, IconButton, useToast } from './ui'

function names(people: Person[]): string {
  const shown = people.slice(0, 3).map(displayName).join(', ')
  return people.length > 3 ? `${shown} and ${people.length - 3} more` : shown
}

// A card is posts an agent gathered under a heading: the first is shown, the
// rest fold away under it.
export function CardView({ card }: { card: Card }) {
  const refresh = useRefresh()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const posts = card.posts
  if (posts.length === 0) return null

  const authors = [...new Map(posts.map((p) => [p.author.domain, p.author])).values()]
  const [lead, ...rest] = posts
  const restAuthors = [...new Map(rest.map((p) => [p.author.domain, p.author])).values()]

  const dissolve = async () => {
    try {
      await call('curation_card_delete', { id: card.id })
      await refresh('timeline')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  return (
    <section className="border-b border-line bg-sunken/45">
      <header className="flex items-start gap-3 px-4 pt-3.5 pb-1">
        <span className="mt-0.5 flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
          <Layers className="size-5" strokeWidth={1.8} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="font-semibold leading-snug">{card.title}</div>
          <div className="mt-0.5 flex items-center gap-2 text-[13px] text-muted">
            <span className="flex -space-x-1.5">
              {authors.slice(0, 5).map((author) => (
                <Avatar key={author.domain} person={author} size={18} className="ring-2 ring-surface" />
              ))}
            </span>
            {plural(posts.length, 'post')} from {authors.length === 1 ? displayName(authors[0]) : plural(authors.length, 'person', 'people')} · gathered by your agent
          </div>
        </div>
        <IconButton label="Ungroup these posts" onClick={dissolve} className="-mt-1 -mr-2">
          <X className="size-4" />
        </IconButton>
      </header>

      {card.summary && <p className="px-4 pt-2 pb-1 pl-17 text-[15px] leading-relaxed text-soft">{card.summary}</p>}

      <div className="mx-4 mt-2.5 mb-3.5 overflow-hidden rounded-2xl border border-line bg-surface">
        <PostCard post={lead} variant="nested" curated />
        {rest.length > 0 && (
          <>
            <button
              type="button"
              onClick={() => setOpen((v) => !v)}
              aria-expanded={open}
              className="flex w-full items-center gap-2 border-t border-line px-4 py-2.5 text-left text-[13px] text-muted transition-colors hover:bg-sunken"
            >
              <ChevronDown className={cx('size-4 transition-transform', open && 'rotate-180')} />
              {open ? `Hide ${plural(rest.length, 'more post')}` : `${plural(rest.length, 'more post')} from ${names(restAuthors)}`}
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
