import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Lock } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { t } from '../lib/i18n'
import { displayName, groupName, groupPath } from '../lib/format'
import type { FollowCounts, FollowList, ListedGroup } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { GroupIcon } from './GroupIcon'
import { LoadMore } from './Layout'
import { PersonAnchor } from './PersonAnchor'
import { Dialog, Empty, ErrorNote, Loading, PersonLine } from './ui'

type List = 'following' | 'followers'

const bold = (n: string) => <b className="font-semibold text-ink">{n}</b>

// How many people someone follows and is followed by, and how many groups they
// show that they are in, leading to who and which they are.
export function FollowNumbers({ domain, counts }: { domain: string; counts: FollowCounts }) {
  const viewer = useViewer()
  const [open, setOpen] = useState<List | 'groups' | null>(null)
  const close = useCallback(() => setOpen(null), [])
  const self = domain === viewer.domain
  const number = (list: List) => {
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
      {counts.groups > 0 &&
        (self && viewer.owner ? (
          <Link to="/groups" className="hover:underline">
            {t.people.countGroups(counts.groups, bold)}
          </Link>
        ) : (
          <button type="button" onClick={() => setOpen('groups')} className="hover:underline">
            {t.people.countGroups(counts.groups, bold)}
          </button>
        ))}
      <Dialog open={!!open} onClose={close} title={open ? t.people[open] : ''} half>
        {open === 'groups' ? (
          <Groups domain={domain} self={self} onLeave={close} />
        ) : (
          open && <People domain={domain} list={open} self={self} onLeave={close} />
        )}
      </Dialog>
    </div>
  )
}

function Groups({ domain, self, onLeave }: { domain: string; self: boolean; onLeave: () => void }) {
  const viewer = useViewer()
  const query = useQuery({
    queryKey: [self ? 'public' : 'person', 'groups', 'shown', domain],
    queryFn: () => call<{ groups: ListedGroup[] }>(self ? 'public_groups' : 'person_groups', self ? {} : { domain }).then((r) => r.groups),
    staleTime: 60_000,
    retry: false,
  })
  if (query.isLoading) return <Loading />
  if (query.isError) return <ErrorNote>{errorMessage(query.error)}</ErrorNote>
  if (!query.data?.length) return <Empty title={t.groups.none} />
  return (
    <ul className="space-y-3">
      {query.data.map((group) => (
        <li key={group.url}>
          {/* Visitors read other people's groups on the group's own site. */}
          <Link to={viewer.owner ? groupPath(group.url, viewer.baseURL) : group.url} onClick={onLeave} className="group flex items-center gap-3">
            <GroupIcon group={{ ...group, name: groupName(group) }} />
            <span className="min-w-0 flex-1">
              <span className="flex items-center gap-1.5">
                <span className="truncate font-semibold group-hover:underline">{groupName(group)}</span>
                {group.visibility === 'private' && <Lock className="size-3.5 shrink-0 text-muted" aria-label={t.groups.membersOnly} />}
              </span>
              <span className="block truncate text-sm text-muted">{t.groups.runBy(group.mine && viewer.owner ? undefined : displayName(group.owner))}</span>
            </span>
            {(group.unconfirmed || group.unverifiable) && (
              <span className="shrink-0 text-[13px] text-muted" title={group.unconfirmed ? t.groups.unconfirmedHint : t.groups.notVerifiableHint}>
                {group.unconfirmed ? t.common.verificationFailed : t.common.notVerifiable}
              </span>
            )}
          </Link>
        </li>
      ))}
    </ul>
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
                  (person.unconfirmed || person.unverifiable) && (
                    <span className="text-[13px] text-muted" title={person.unconfirmed ? t.people.unconfirmedHint : t.common.unreachableHint}>
                      {person.unconfirmed ? t.common.verificationFailed : t.common.notVerifiable}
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
