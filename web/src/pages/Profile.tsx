import { useCallback, useState } from 'react'
import { Link } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Copy, Rss } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { banner, displayName } from '../lib/format'
import type { PersonDetail, PostList, PublicProfile } from '../lib/types'
import { useTab } from '../lib/tab'
import { useViewer } from '../lib/viewer'
import { DetailList } from '../components/Details'
import { FollowNumbers } from '../components/Follows'
import { LoadMore } from '../components/Layout'
import { PostCard } from '../components/PostCard'
import { Avatar, Button, Dialog, Empty, ErrorNote, Loading, MovedNote, Tabs, useTitle, useToast } from '../components/ui'

export function ProfilePage() {
  const viewer = useViewer()
  const toast = useToast()
  const [following, setFollowing] = useState(false)
  const [tab, setTab] = useTab(['posts', 'groups', 'replies'] as const)

  const profile = useQuery({ queryKey: ['public', 'profile'], queryFn: () => call<PublicProfile>('public_profile') })
  // The owner sees all their details, with those not for everyone marked.
  const ownDetails = useQuery({
    queryKey: ['details', 'own'],
    queryFn: () => call<{ details: PersonDetail[] }>('person_details', { domain: viewer.profile.domain }),
    enabled: viewer.owner,
  })
  const details = viewer.owner ? ownDetails.data?.details : profile.data?.details
  // The owner sees everything they posted, restricted items included;
  // visitors see what is public.
  const op = viewer.owner ? 'post_list' : 'public_timeline'
  const posts = useInfiniteQuery({
    queryKey: [viewer.owner ? 'posts' : 'public', 'timeline', tab],
    queryFn: ({ pageParam }) => call<PostList>(op, { only: tab, before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = posts
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])

  const person = profile.data?.profile ?? viewer.profile
  useTitle(`${displayName(person)} (@${person.domain})`)
  const list = posts.data?.pages.flatMap((page) => page.posts) ?? []

  return (
    <>
      <div className="h-28 sm:h-33" style={{ background: banner(person.domain) }} />
      <div className="px-5 pb-4">
        <div className="flex items-start justify-between">
          <Avatar person={person} size={88} className="-mt-11 ring-4 ring-surface" />
          <div className="flex gap-2.5 pt-4">
            {profile.data && (
              <a
                href={profile.data.feed_url}
                className="inline-flex size-9.5 items-center justify-center rounded-full border border-line text-soft transition-colors hover:bg-sunken"
                aria-label="JSON Feed"
                title="JSON Feed, for feed readers"
              >
                <Rss className="size-4" />
              </a>
            )}
            {viewer.owner ? (
              <Link to="/settings" className="inline-flex h-9.5 items-center rounded-full border border-line px-4.5 text-sm font-medium transition-colors hover:bg-sunken">
                Edit profile
              </Link>
            ) : (
              <Button variant="primary" onClick={() => setFollowing(true)}>
                Follow
              </Button>
            )}
          </div>
        </div>
        <h1 className="mt-3 text-[22px] leading-tight font-bold tracking-tight">{displayName(person)}</h1>
        <div className="text-muted">@{person.domain}</div>
        {person.summary && <p className="mt-3 whitespace-pre-wrap text-[15px]">{person.summary}</p>}
        {details && <DetailList details={details} domain={person.domain} own />}
        {person.moved_to && (
          <MovedNote name={displayName(person)}>
            <a href={`${location.protocol}//${person.moved_to}/`} className="font-medium text-accent hover:underline">
              Go to {person.moved_to}
            </a>
          </MovedNote>
        )}
        {profile.data && <FollowNumbers domain={person.domain} counts={profile.data} />}
      </div>

      <Tabs
        value={tab}
        onChange={setTab}
        options={[
          { value: 'posts', label: 'Posts' },
          { value: 'groups', label: 'Groups' },
          { value: 'replies', label: 'Replies' },
        ]}
      />

      {posts.isLoading ? (
        <Loading />
      ) : posts.isError ? (
        <ErrorNote className="m-4">{errorMessage(posts.error)}</ErrorNote>
      ) : list.length === 0 ? (
        tab === 'replies' ? (
          <Empty title="No replies yet" />
        ) : tab === 'groups' ? (
          <Empty title="No posts in groups">
            {viewer.owner ? 'What you post in groups appears here. Visitors see the posts in public groups.' : `Posts by ${displayName(person)} in public groups appear here.`}
          </Empty>
        ) : (
          <Empty title="No posts yet">{viewer.owner ? 'What you publish appears here, for anyone who visits.' : `${displayName(person)} has not published anything public.`}</Empty>
        )
      ) : (
        <>
          {list.map((post) => (
            <PostCard key={post.url} post={post} />
          ))}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}

      <Dialog open={following} onClose={() => setFollowing(false)} title={`Follow ${displayName(person)}`}>
        <p className="text-sm text-soft">
          Atoll has no central service: everyone publishes from their own domain. To follow {displayName(person)}, enter this domain in your own
          Atoll instance.
        </p>
        <div className="mt-4 flex items-center gap-2 rounded-xl border border-line bg-sunken px-3.5 py-2.5">
          <code className="min-w-0 flex-1 truncate font-mono text-sm">{person.domain}</code>
          <Button
            size="sm"
            onClick={async () => {
              await navigator.clipboard?.writeText(person.domain)
              toast('Domain copied')
            }}
          >
            <Copy className="size-3.5" /> Copy
          </Button>
        </div>
        {profile.data && (
          <p className="mt-4 text-sm text-muted">
            No instance of your own? Any feed reader can subscribe to the{' '}
            <a href={profile.data.feed_url} className="text-accent hover:underline">
              JSON Feed
            </a>
            .
          </p>
        )}
      </Dialog>
    </>
  )
}
