import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Bot, RefreshCw, Sparkles, X } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx } from '../lib/format'
import type { CurationState, Timeline } from '../lib/types'
import { CardView } from '../components/CardView'
import { Composer } from '../components/Composer'
import { LoadMore } from '../components/Layout'
import { PostCard } from '../components/PostCard'
import { Empty, ErrorNote, IconButton, Loading, PageHeader, Segmented, useToast } from '../components/ui'

type View = 'curated' | 'chronological'
type Scope = 'all' | 'following' | 'groups'

function stored<T extends string>(key: string, fallback: T): T {
  try {
    return (localStorage.getItem(key) as T) || fallback
  } catch {
    return fallback
  }
}

export function HomePage() {
  const refresh = useRefresh()
  const toast = useToast()
  const [view, setViewState] = useState<View>(() => stored('atoll.view', 'curated'))
  const [scope, setScope] = useState<Scope>('all')
  const [pulling, setPulling] = useState(false)
  const [hintDismissed, setHintDismissed] = useState(() => stored<string>('atoll.agent-hint', '') === 'dismissed')

  const setView = (next: View) => {
    setViewState(next)
    try {
      localStorage.setItem('atoll.view', next)
    } catch {
      // Private browsing: the choice lasts for this visit.
    }
  }

  const timeline = useInfiniteQuery({
    queryKey: ['timeline', view, scope],
    queryFn: ({ pageParam }) => call<Timeline>('timeline_get', { view, scope, before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  const curation = useQuery({ queryKey: ['curation'], queryFn: () => call<CurationState>('curation_get') })

  const pull = async () => {
    setPulling(true)
    try {
      await call('timeline_refresh')
      await refresh('timeline', 'notifications', 'session')
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setPulling(false)
    }
  }

  const { fetchNextPage, hasNextPage, isFetchingNextPage } = timeline
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])
  const entries = timeline.data?.pages.flatMap((page) => page.entries) ?? []
  const neverCurated = curation.data && !curation.data.reviewed_until && !curation.data.instructions

  return (
    <>
      <PageHeader title="Home">
        <Segmented<View>
          value={view}
          onChange={setView}
          options={[
            {
              value: 'curated',
              label: (
                <>
                  <Sparkles className="size-3.5" /> For you
                </>
              ),
            },
            { value: 'chronological', label: 'Latest' },
          ]}
        />
        <IconButton label="Check for new posts" onClick={pull} disabled={pulling} className="-mr-2">
          <RefreshCw className={cx('size-4.5', pulling && 'animate-spin')} />
        </IconButton>
      </PageHeader>

      <div className="border-b border-line">
        <Composer />
      </div>

      <div className="flex items-center gap-1.5 border-b border-line px-4 py-2">
        {(['all', 'following', 'groups'] as Scope[]).map((value) => (
          <button
            key={value}
            type="button"
            onClick={() => setScope(value)}
            className={cx(
              'h-7.5 rounded-full px-3 text-[13px] font-medium transition-colors',
              scope === value ? 'bg-ink text-canvas' : 'text-muted hover:bg-sunken hover:text-ink',
            )}
          >
            {value === 'all' ? 'Everything' : value === 'following' ? 'People' : 'Groups'}
          </button>
        ))}
      </div>

      {view === 'curated' && neverCurated && !hintDismissed && entries.length > 0 && (
        <div className="flex items-start gap-3 border-b border-line bg-accent-soft/50 px-4 py-3 text-sm">
          <Bot className="mt-0.5 size-5 shrink-0 text-accent" />
          <p className="flex-1 text-soft">
            This view is yours to shape. <Link to="/settings#agents" className="font-medium text-accent hover:underline">Connect an agent</Link> and
            it can highlight what matters, fold what does not, and group posts about the same thing.
          </p>
          <IconButton
            label="Dismiss"
            className="-mt-1.5 -mr-2"
            onClick={() => {
              setHintDismissed(true)
              try {
                localStorage.setItem('atoll.agent-hint', 'dismissed')
              } catch {
                // Shown again next visit.
              }
            }}
          >
            <X className="size-4" />
          </IconButton>
        </div>
      )}

      {timeline.isLoading ? (
        <Loading />
      ) : timeline.isError ? (
        <ErrorNote className="m-4">{errorMessage(timeline.error)}</ErrorNote>
      ) : entries.length === 0 ? (
        <Empty title="Nothing here yet">
          {scope === 'groups' ? (
            <>
              Posts from your groups show up here. <Link to="/groups" className="text-accent hover:underline">Find or start a group</Link>.
            </>
          ) : (
            <>
              Write something above, or <Link to="/people" className="text-accent hover:underline">follow someone</Link> by their domain.
            </>
          )}
        </Empty>
      ) : (
        <>
          {entries.map((entry) =>
            entry.kind === 'card' && entry.card ? (
              <CardView key={'card:' + entry.card.id} card={entry.card} />
            ) : entry.post ? (
              <PostCard key={entry.post.id} post={entry.post} curated={view === 'curated'} />
            ) : null,
          )}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}
    </>
  )
}
