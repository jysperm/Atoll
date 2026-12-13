import { useState } from 'react'
import { ChevronDown, Sparkle, X } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, names, plural } from '../lib/format'
import type { Person, Post, Stack } from '../lib/types'
import { PostCard } from './PostCard'
import { Avatar, IconButton, useToast } from './ui'

function authorsOf(posts: Post[]): Person[] {
  return [...new Map(posts.map((p) => [p.author.domain, p.author])).values()]
}

// A stack is posts an agent gathered under a heading: the first is shown, the
// rest fold away under it. Only the posts in it open; the stack does not.
export function StackView({ stack }: { stack: Stack }) {
  const refresh = useRefresh()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const posts = stack.posts
  if (posts.length === 0) return null
  const authors = authorsOf(posts)
  const [lead, ...rest] = posts

  const ungroup = async () => {
    try {
      await call('curation_stack_delete', { id: stack.id })
      await refresh('timeline')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  return (
    <section className="border-b border-line px-4 py-3.5">
      <header className="flex items-start gap-3">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
          <Sparkle className="size-5" strokeWidth={1.8} aria-label="From your agent" />
        </span>
        <div className="min-w-0 flex-1">
          <h2 className="leading-[22px] font-semibold">{stack.title}</h2>
          <div className="mt-1 flex items-center gap-2 text-[13px] text-muted">
            <span className="flex -space-x-1.5">
              {authors.slice(0, 5).map((author) => (
                <Avatar key={author.domain} person={author} size={20} className="ring-2 ring-surface" />
              ))}
            </span>
            {plural(posts.length, 'post')} from {authors.length === 1 ? displayName(authors[0]) : plural(authors.length, 'person', 'people')}
          </div>
          {stack.summary && <p className="mt-1.5 text-soft">{stack.summary}</p>}
        </div>
        <IconButton label="Ungroup these posts" onClick={ungroup} className="-mt-1.5 -mr-2">
          <X className="size-4" />
        </IconButton>
      </header>

      <div className="mt-2.5 overflow-hidden rounded-2xl border border-line">
        <PostCard post={lead} curated boxed />
        {rest.length > 0 && (
          <>
            <button
              type="button"
              onClick={() => setOpen((v) => !v)}
              aria-expanded={open}
              className="flex w-full items-center gap-3 border-t border-line px-4 py-2.5 text-left text-[14px] text-muted transition-colors hover:bg-sunken hover:text-ink"
            >
              <span className="flex w-10 shrink-0 justify-center">
                <ChevronDown className={cx('size-4 transition-transform', open && 'rotate-180')} />
              </span>
              <span className="min-w-0 truncate">{open ? 'Show less' : `${plural(rest.length, 'more post')} from ${names(authorsOf(rest), 3)}`}</span>
            </button>
            {open &&
              rest.map((post) => (
                <div key={post.url} className="border-t border-line">
                  <PostCard post={post} curated boxed />
                </div>
              ))}
          </>
        )}
      </div>
    </section>
  )
}
