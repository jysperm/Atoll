import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Compass, Shuffle } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { cx } from '../lib/format'
import { useDiscovery } from '../lib/discovery'
import { releasesURL } from '../lib/viewer'
import type { DiscoveredPost, DiscoveryState, Post } from '../lib/types'
import { PostCard } from '../components/PostCard'
import { DownloadProgress } from '../components/DownloadProgress'
import { Button, Empty, ErrorNote, ExpBadge, Input, Loading, PageHeader } from '../components/ui'

export function DiscoverPage() {
  const [params, setParams] = useSearchParams()
  const query = params.get('q') ?? ''
  const state = useDiscovery()
  const results = useQuery({
    queryKey: ['discover', query],
    queryFn: () => call<{ posts: DiscoveredPost[] }>('discover', { query, limit: 30 }),
    enabled: !!query && !!state.data?.ready,
    staleTime: 5 * 60_000,
  })

  return (
    <>
      <PageHeader title="Discover" badge={<ExpBadge />} />
      {!state.data ? (
        state.isError ? <ErrorNote className="m-4">{errorMessage(state.error)}</ErrorNote> : <Loading />
      ) : !state.data.enabled ? (
        <SwitchOn />
      ) : !state.data.ready ? (
        <Empty title="Getting ready" icon={<Compass className="size-5" />}>
          Your instance is downloading the model it needs to understand what posts are about. This happens once.
          <DownloadProgress state={state.data} />
        </Empty>
      ) : (
        <>
          <SearchBox key={query} initial={query} onSearch={(q) => setParams(q ? { q } : {})} />
          {state.data.instances === 0 && !!state.data.apart && (
            <p className="border-b border-line bg-sunken px-4 py-3 text-[14px] text-soft">
              Other instances use a different version of the index, so their posts cannot be found from here.{' '}
              <a href={releasesURL} target="_blank" rel="noopener noreferrer" className="font-medium text-accent hover:underline">
                Update Atoll
              </a>
            </p>
          )}
          {!query ? (
            <RandomPosts state={state.data} />
          ) : results.isLoading ? (
            <Loading />
          ) : results.isError ? (
            <ErrorNote className="m-4">{errorMessage(results.error)}</ErrorNote>
          ) : results.data?.posts.length === 0 ? (
            <Empty title="Nothing found" icon={<Compass className="size-5" />}>
              {state.data.instances > 0 ? 'Nobody has published anything about this yet.' : alone(state.data)}
            </Empty>
          ) : (
            results.data?.posts.map((post) => <PostCard key={post.url} post={post} note={<Match post={post} />} />)
          )}
        </>
      )}
    </>
  )
}

function alone(state: DiscoveryState) {
  return state.apart ? 'There are no instances yours can search at the moment.' : 'Your instance has not found any others that take part yet.'
}

// What is shown before searching: posts on a few topics picked at random. They
// stay while the page has been left for less than a few minutes, so that coming
// back from a post finds them again.
function RandomPosts({ state }: { state: DiscoveryState }) {
  const results = useQuery({
    queryKey: ['discover-random'],
    queryFn: () => call<{ posts: Post[] }>('discover', { random: true, limit: 20 }),
    staleTime: Infinity,
    gcTime: 5 * 60_000,
  })
  const posts = results.data && distinct(results.data.posts)
  return (
    <>
      <div className="flex items-center justify-between gap-3 border-b border-line py-2 pr-2 pl-4 text-[13px] text-muted">
        <span>Picked at random from across the network</span>
        <Button size="sm" variant="ghost" busy={results.isFetching} onClick={() => results.refetch()}>
          {!results.isFetching && <Shuffle className="size-4" aria-hidden />}
          Shuffle
        </Button>
      </div>
      {results.isError ? (
        <ErrorNote className="m-4">{errorMessage(results.error)}</ErrorNote>
      ) : !posts ? (
        <Loading />
      ) : posts.length === 0 ? (
        <Empty title="Nothing here yet" icon={<Compass className="size-5" />}>
          {state.instances > 0 ? 'Nobody has published anything that can be found yet.' : alone(state)}
        </Empty>
      ) : (
        <div className={cx('transition-opacity', results.isFetching && 'opacity-50')}>
          {posts.map((post) => (
            <PostCard key={post.url} post={post} />
          ))}
        </div>
      )}
    </>
  )
}

// Replies come with what they reply to, so a post with several replies among the
// results would be shown several times; only the first of them is kept.
function distinct(posts: Post[]) {
  const shown = new Set<string>()
  return posts.filter((post) => {
    const urls = [post.url, ...(post.reply_to ? [post.reply_to.url] : [])]
    if (urls.some((url) => shown.has(url))) return false
    urls.forEach((url) => shown.add(url))
    return true
  })
}

const matches = {
  close: { label: 'Close match', bars: 3 },
  related: { label: 'Related', bars: 2 },
  loose: { label: 'Loosely related', bars: 1 },
}

function Match({ post }: { post: DiscoveredPost }) {
  const match = matches[post.match]
  return (
    <span className="flex items-center gap-1.5" title={`Similarity ${post.score.toFixed(2)}`}>
      <span className="flex items-end gap-0.5" aria-hidden>
        {[1, 2, 3].map((n) => (
          <span key={n} className={cx('w-[3px] rounded-full', n <= match.bars ? 'bg-accent' : 'bg-line')} style={{ height: 4 + n * 3 }} />
        ))}
      </span>
      <span className={cx(post.match === 'close' && 'font-medium text-accent')}>{match.label}</span>
    </span>
  )
}

function SearchBox({ initial, onSearch }: { initial: string; onSearch: (query: string) => void }) {
  const [text, setText] = useState(initial)
  return (
    <form
      className="flex gap-2 border-b border-line px-4 py-4"
      onSubmit={(event) => {
        event.preventDefault()
        onSearch(text.trim())
      }}
    >
      <Input value={text} onChange={(event) => setText(event.target.value)} type="search" enterKeyHint="search" aria-label="What to find posts about" placeholder="A topic, a question, a description" maxLength={500} />
      <Button type="submit" variant="primary" disabled={!text.trim()}>
        Search
      </Button>
    </form>
  )
}

function SwitchOn() {
  const client = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const enable = async () => {
    setBusy(true)
    setError('')
    try {
      client.setQueryData(['discovery'], await call<DiscoveryState>('discovery_set', { enabled: true }))
    } catch (err) {
      setError(errorMessage(err))
      setBusy(false)
    }
  }
  return (
    <Empty title="Find posts beyond the people you follow" icon={<Compass className="size-5" />}>
      <p>
        Instances that take part keep an index of public posts together, with no one in charge of it. Your public posts can then be found by anyone, and your server does a share of the work. It
        needs about 240 MB of disk, and about 300 MB of memory while it is working.
      </p>
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <Button className="mt-4" variant="primary" busy={busy} onClick={enable}>
        Switch on discovery
      </Button>
    </Empty>
  )
}
