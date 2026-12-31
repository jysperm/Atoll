import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Bot, RefreshCw, Sparkle, X } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx } from '../lib/format'
import { t } from '../lib/i18n'
import type { CheckIn, Timeline } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { ChatList } from '../components/ChatList'
import { Composer } from '../components/Composer'
import { LoadMore } from '../components/Layout'
import { PostCard } from '../components/PostCard'
import { StackView } from '../components/StackView'
import { Empty, ErrorNote, IconButton, Loading, PageHeader, Segmented, useToast } from '../components/ui'

type View = 'curated' | 'chronological' | 'chats'

function stored<T extends string>(key: string, fallback: T): T {
  try {
    return (localStorage.getItem(key) as T) || fallback
  } catch {
    return fallback
  }
}

export function TimelinePage() {
  const refresh = useRefresh()
  const toast = useToast()
  const { agentsProactive } = useViewer()
  const [view, setViewState] = useState<View>(() => stored('atoll.view', 'curated'))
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
    queryKey: ['timeline', view],
    queryFn: ({ pageParam }) => call<Timeline>('timeline_get', { view, before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled: view !== 'chats',
  })
  const checkIn = useQuery({ queryKey: ['check-in'], queryFn: () => call<CheckIn>('check_in'), enabled: agentsProactive })

  const pull = async () => {
    setPulling(true)
    try {
      await call('timeline_refresh')
      await refresh('timeline', 'chats', 'notifications', 'session', 'topics')
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setPulling(false)
    }
  }

  const { fetchNextPage, hasNextPage, isFetchingNextPage } = timeline
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])
  const entries = timeline.data?.pages.flatMap((page) => page.entries) ?? []
  const neverCurated = agentsProactive && checkIn.data && !checkIn.data.timeline.reviewed_until && !checkIn.data.memory.text

  return (
    <>
      <PageHeader title={t.nav.timeline}>
        <Segmented<View>
          value={view}
          onChange={setView}
          options={[
            {
              value: 'curated',
              label: (
                <>
                  {agentsProactive && <Sparkle className="size-3.5 max-sm:hidden" />} {t.timeline.forYou}
                </>
              ),
            },
            { value: 'chronological', label: t.timeline.latest },
            { value: 'chats', label: t.chat.chats },
          ]}
        />
        <IconButton label={t.timeline.refresh} onClick={pull} disabled={pulling} className="-mr-2">
          <RefreshCw className={cx('size-4.5', pulling && 'animate-spin')} />
        </IconButton>
      </PageHeader>

      {view !== 'chats' && (
        <div className="border-b border-line">
          <Composer />
        </div>
      )}

      {view === 'curated' && neverCurated && !hintDismissed && entries.length > 0 && (
        <div className="flex items-start gap-3 border-b border-line bg-accent-soft/50 px-4 py-3 text-sm">
          <Bot className="mt-0.5 size-5 shrink-0 text-accent" />
          <p className="flex-1 text-soft">
            {t.timeline.agentHint((text) => (
              <Link to="/settings#agents" className="font-medium text-accent hover:underline">
                {text}
              </Link>
            ))}
          </p>
          <IconButton
            label={t.common.dismiss}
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

      {view === 'chats' ? (
        <ChatList />
      ) : timeline.isLoading ? (
        <Loading />
      ) : timeline.isError ? (
        <ErrorNote className="m-4">{errorMessage(timeline.error)}</ErrorNote>
      ) : entries.length === 0 ? (
        <Empty title={t.timeline.empty}>
          {t.timeline.emptyText((text) => (
            <Link to="/people" className="text-accent hover:underline">
              {text}
            </Link>
          ))}
        </Empty>
      ) : (
        <>
          {entries.map((entry) =>
            entry.kind === 'stack' && entry.stack ? (
              <StackView key={'stack:' + entry.stack.id} stack={entry.stack} />
            ) : entry.post ? (
              <PostCard key={entry.post.url} post={entry.post} curated={view === 'curated'} />
            ) : null,
          )}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}
    </>
  )
}
