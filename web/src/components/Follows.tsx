import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery } from '@tanstack/react-query'
import { call, errorMessage } from '../lib/api'
import { t } from '../lib/i18n'
import type { FollowCounts, FollowList } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { LoadMore } from './Layout'
import { PersonAnchor } from './PersonAnchor'
import { Dialog, Empty, ErrorNote, Loading, PersonLine } from './ui'

type List = 'following' | 'followers'

// How many people someone follows and is followed by, leading to who they are.
export function FollowNumbers({ domain, counts }: { domain: string; counts: FollowCounts }) {
  const viewer = useViewer()
  const [open, setOpen] = useState<List | null>(null)
  const close = useCallback(() => setOpen(null), [])
  const self = domain === viewer.domain
  const number = (list: List) => {
    const bold = (n: string) => <b className="font-semibold text-ink">{n}</b>
    const text = list === 'following' ? t.people.countFollowing(counts.following, bold) : t.people.countFollowers(counts.followers, bold)
    if (self && viewer.owner) {
      // The owner's own page also has those the number leaves out.
      return (
        <Link to={`/people?tab=${list}`} className="hover:underline">
          {text}
        </Link>
      )
    }
    if (counts[list] === 0 || (list === 'following' && !counts.show_following)) return <span>{text}</span>
    return (
      <button type="button" onClick={() => setOpen(list)} className="hover:underline">
        {text}
      </button>
    )
  }
  return (
    <div className="mt-3 flex gap-4 text-sm text-muted">
      {number('following')}
      {number('followers')}
      <Dialog open={!!open} onClose={close} title={open === 'following' ? t.people.following : t.people.followers} half>
        {open && <People domain={domain} list={open} self={self} onLeave={close} />}
      </Dialog>
    </div>
  )
}

function People({ domain, list, self, onLeave }: { domain: string; list: List; self: boolean; onLeave: () => void }) {
  const query = useInfiniteQuery({
    queryKey: [self ? 'public' : 'person', 'follows', domain, list],
    queryFn: ({ pageParam }) => call<FollowList>(self ? `public_${list}` : `person_${list}`, { ...(self ? {} : { domain }), before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    staleTime: 60_000,
    retry: false,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = query
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])
  if (query.isLoading) return <Loading />
  if (query.isError) return <ErrorNote>{errorMessage(query.error)}</ErrorNote>
  const people = query.data?.pages.flatMap((page) => page.people) ?? []
  if (people.length === 0) return <Empty title={t.people.nobodyToShow} />
  return (
    <>
      <ul className="space-y-3" onClick={(event) => (event.target as Element).closest('a') && onLeave()}>
        {people.map((person) => (
          <li key={person.domain}>
            <PersonAnchor person={person}>
              <PersonLine
                person={person}
                trailing={
                  person.unconfirmed && (
                    <span className="text-[13px] text-muted" title={t.people.unconfirmedHint}>
                      {t.common.notConfirmed}
                    </span>
                  )
                }
              />
            </PersonAnchor>
          </li>
        ))}
      </ul>
      <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
    </>
  )
}
