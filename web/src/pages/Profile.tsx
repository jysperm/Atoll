import { useCallback, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { Copy, GalleryHorizontalEnd, Rss } from 'lucide-react'
import { call, errorMessage } from '../lib/api'
import { banner, collectionPath, displayName } from '../lib/format'
import { t } from '../lib/i18n'
import type { PersonDetail, PostList, PublicProfile } from '../lib/types'
import { useTab } from '../lib/tab'
import { useViewer } from '../lib/viewer'
import { DetailList } from '../components/Details'
import { CollectionForm, CollectionShelf, useCollections } from '../components/Collections'
import { FollowNumbers } from '../components/Follows'
import { LoadMore } from '../components/Layout'
import { OwnAsk } from '../components/OwnAsk'
import { PostCard } from '../components/PostCard'
import { Summary } from '../components/Summary'
import { AskButton, Avatar, Button, Dialog, Empty, ErrorNote, IconButton, Loading, MovedNote, Tabs, useTitle, useToast } from '../components/ui'

const tabs = ['posts', 'groups', 'replies'] as const
// What is posted in groups is not listed for visitors.
const visitorTabs = tabs.filter((tab) => tab !== 'groups')

export function ProfilePage() {
  const viewer = useViewer()
  const toast = useToast()
  const navigate = useNavigate()
  // What a visitor wants to do, which takes an instance of their own.
  const [wish, setWish] = useState<'follow' | 'ask'>()
  const [creating, setCreating] = useState(false)
  const collections = useCollections()
  const [tab, setTab] = useTab(viewer.owner ? tabs : visitorTabs)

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
                title={t.people.feedHint}
              >
                <Rss className="size-4" />
              </a>
            )}
            {/* With the first one, the row of collections has this button. */}
            {viewer.owner && collections.data?.length === 0 && (
              <IconButton label={t.collections.new} onClick={() => setCreating(true)} className="size-9.5 border border-line text-soft">
                <GalleryHorizontalEnd className="size-4" />
              </IconButton>
            )}
            {viewer.owner ? (
              <>
                <OwnAsk />
                <Link to="/settings" className="inline-flex h-9.5 items-center rounded-full border border-line px-4.5 text-sm font-medium transition-colors hover:bg-sunken">
                  {t.people.editProfile}
                </Link>
              </>
            ) : (
              <>
                {profile.data?.agent_answers && <AskButton name={displayName(person)} note={profile.data.agent_note} onClick={() => setWish('ask')} />}
                <Button variant="primary" onClick={() => setWish('follow')}>
                  {t.people.follow}
                </Button>
              </>
            )}
          </div>
        </div>
        <h1 className="mt-3 text-[22px] leading-tight font-bold tracking-tight">{displayName(person)}</h1>
        <div className="text-muted">@{person.domain}</div>
        <Summary of={person} className="mt-3" />
        {details && <DetailList details={details} domain={person.domain} own />}
        {person.moved_to && (
          <MovedNote name={displayName(person)}>
            <a href={`${location.protocol}//${person.moved_to}/`} className="font-medium text-accent hover:underline">
              {t.people.goTo(person.moved_to)}
            </a>
          </MovedNote>
        )}
        {profile.data && <FollowNumbers domain={person.domain} counts={profile.data} />}
      </div>

      <CollectionShelf collections={collections.data} onCreate={viewer.owner ? () => setCreating(true) : undefined} />
      {creating && <CollectionForm onClose={() => setCreating(false)} onSaved={(c) => navigate(collectionPath(c.url, viewer.baseURL))} />}

      <Tabs
        value={tab}
        onChange={setTab}
        options={(viewer.owner ? tabs : visitorTabs).map((value) => ({ value, label: t.people[value] }))}
      />

      {posts.isLoading ? (
        <Loading />
      ) : posts.isError ? (
        <ErrorNote className="m-4">{errorMessage(posts.error)}</ErrorNote>
      ) : list.length === 0 ? (
        tab === 'replies' ? (
          <Empty title={t.people.noReplies} />
        ) : tab === 'groups' ? (
          <Empty title={t.people.noGroupPosts}>{t.people.noGroupPostsOwn}</Empty>
        ) : (
          <Empty title={t.people.noPosts}>{viewer.owner ? t.people.noPostsOwn : t.people.noPostsPublic(displayName(person))}</Empty>
        )
      ) : (
        <>
          {list.map((post) => (
            <PostCard key={post.url} post={post} />
          ))}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}

      <Dialog open={!!wish} onClose={() => setWish(undefined)} title={wish === 'ask' ? t.ask.person(displayName(person)) : t.people.followTitle(displayName(person))}>
        {wish === 'ask' && profile.data?.agent_note && <p className="mb-3 text-sm text-muted [overflow-wrap:anywhere]">{profile.data.agent_note}</p>}
        <p className="text-sm text-soft">{wish === 'ask' ? t.ask.visitorText(displayName(person)) : t.people.followText(displayName(person))}</p>
        <div className="mt-4 flex items-center gap-2 rounded-xl border border-line bg-sunken px-3.5 py-2.5">
          <code className="min-w-0 flex-1 truncate font-mono text-sm">{person.domain}</code>
          <Button
            size="sm"
            onClick={async () => {
              await navigator.clipboard?.writeText(person.domain)
              toast(t.people.domainCopied)
            }}
          >
            <Copy className="size-3.5" /> {t.common.copy}
          </Button>
        </div>
        {wish === 'follow' && profile.data && (
          <p className="mt-4 text-sm text-muted">
            {t.people.feedReader((text) => (
              <a href={profile.data.feed_url} className="text-accent hover:underline">
                {text}
              </a>
            ))}
          </p>
        )}
      </Dialog>
    </>
  )
}
