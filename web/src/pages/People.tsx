import { useCallback, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, CircleAlert, Ellipsis, ExternalLink, EyeOff, Globe, Users } from 'lucide-react'
import { ApiError, call, errorMessage, useRefresh } from '../lib/api'
import { displayName, personPath } from '../lib/format'
import { useTab } from '../lib/tab'
import type { Connection, FollowCounts, PersonDetail, PostList } from '../lib/types'
import { DetailList } from '../components/Details'
import { FollowNumbers } from '../components/Follows'
import { LoadMore } from '../components/Layout'
import { PostCard } from '../components/PostCard'
import { Avatar, Badge, Button, Empty, ErrorNote, IconButton, Input, Loading, Menu, MovedNote, PageHeader, PersonLine, Segmented, Tabs, useToast } from '../components/ui'

function cleanDomain(value: string): string {
  return value.trim().replace(/^@/, '').replace(/^https?:\/\//, '').replace(/\/.*$/, '').toLowerCase()
}

export function PeoplePage() {
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const tab = params.get('tab') === 'followers' ? 'followers' : 'following'
  const [domain, setDomain] = useState('')
  const list = useQuery({
    queryKey: ['person', tab],
    queryFn: () => call<{ people: Connection[] }>(tab === 'following' ? 'following_list' : 'followers_list'),
  })
  const people = list.data?.people ?? []
  const find = () => {
    const clean = cleanDomain(domain)
    if (clean) navigate(personPath(clean))
  }

  return (
    <>
      <PageHeader title="People" />
      <div className="border-b border-line px-4 py-4">
        <div className="flex gap-2">
          <Input
            value={domain}
            onChange={(event) => setDomain(event.target.value)}
            onKeyDown={(event) => event.key === 'Enter' && find()}
            placeholder="Find someone by their domain, like alice.example"
            autoCapitalize="none"
            spellCheck={false}
            inputMode="url"
          />
          <Button variant="primary" onClick={find} disabled={!cleanDomain(domain)}>
            Find
          </Button>
        </div>
      </div>
      <div className="border-b border-line px-4 py-2">
        <Segmented
          value={tab}
          onChange={(next) => setParams(next === 'followers' ? { tab: next } : {}, { replace: true })}
          options={[
            { value: 'following', label: 'Following' },
            { value: 'followers', label: 'Followers' },
          ]}
        />
      </div>
      {list.isLoading ? (
        <Loading />
      ) : list.isError ? (
        <ErrorNote className="m-4">{errorMessage(list.error)}</ErrorNote>
      ) : people.length === 0 ? (
        <Empty title={tab === 'following' ? 'You are not following anyone' : 'No followers yet'} icon={<Users className="size-5" />}>
          {tab === 'following'
            ? 'People are identified by their domain. Enter one above to see who is there.'
            : 'People who follow you from their own instance appear here, unless they chose to follow quietly.'}
        </Empty>
      ) : (
        people.map((person) => (
          <Link key={person.domain} to={personPath(person.domain)} className="flex items-center gap-2 border-b border-line px-4 py-3 transition-colors hover:bg-sunken/60">
            <div className="min-w-0 flex-1">
              <PersonLine person={person} />
            </div>
            {person.last_error && (
              <span title={`Their feed could not be read: ${person.last_error}`} className="text-danger">
                <CircleAlert className="size-4.5" />
              </span>
            )}
            {person.moved_to && <Badge tone="accent">Moved</Badge>}
            {tab === 'following' && person.silent && <Badge>Quietly</Badge>}
            {tab === 'following' && person.follows_you && <Badge>Follows you</Badge>}
            {tab === 'followers' && person.following && <Badge tone="accent">Following</Badge>}
          </Link>
        ))
      )}
    </>
  )
}

export function PersonPage() {
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const domain = cleanDomain(useParams().domain ?? '')
  const [busy, setBusy] = useState(false)
  const [tab, setTab] = useTab(['posts', 'groups'] as const)

  const person = useQuery({
    queryKey: ['person', 'lookup', domain],
    queryFn: () => call<Connection>('person_lookup', { domain }),
    enabled: !!domain,
    retry: false,
  })
  // The domain looked up can redirect to another one.
  const address = person.data?.domain ?? domain
  const posts = useInfiniteQuery({
    queryKey: ['person', tab, address],
    queryFn: ({ pageParam }) => call<PostList>('person_posts', { domain: address, groups: tab === 'groups', before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled: !!person.data?.atoll,
  })
  const counts = useQuery({
    queryKey: ['person', 'counts', address],
    queryFn: () => call<FollowCounts>('person_counts', { domain: address }),
    enabled: !!person.data?.atoll,
    retry: false,
  })
  const details = useQuery({
    queryKey: ['person', 'details', address],
    queryFn: () => call<{ details: PersonDetail[] }>('person_details', { domain: address }),
    enabled: !!person.data?.atoll,
    retry: false,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = posts
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])

  const back = (
    <IconButton label="Back" className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate('/people'))}>
      <ArrowLeft className="size-5" />
    </IconButton>
  )

  if (person.isLoading) {
    return (
      <>
        <PageHeader title={domain} back={back} />
        <Loading />
      </>
    )
  }
  if (!person.data) {
    const unreachable = person.error instanceof ApiError && person.error.status === 502
    return (
      <>
        <PageHeader title={domain || 'Person'} back={back} />
        <Empty title={unreachable ? `Could not reach ${domain}` : 'Nobody found'}>
          {unreachable ? 'The domain did not answer. Check the spelling, or try again later.' : errorMessage(person.error ?? new Error('Enter a domain to look someone up.'))}
        </Empty>
      </>
    )
  }

  const who = person.data
  const follow = async (silent: boolean) => {
    setBusy(true)
    try {
      await call('follow', { domain: address, silent })
      await refresh('person', 'public', 'timeline')
      toast(silent ? `Following ${displayName(who)} quietly` : `Following ${displayName(who)}`)
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const unfollow = async () => {
    setBusy(true)
    try {
      await call('unfollow', { domain: address })
      await refresh('person', 'public', 'timeline')
      toast(`Unfollowed ${displayName(who)}`)
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const list = posts.data?.pages.flatMap((page) => page.posts) ?? []
  return (
    <>
      <PageHeader title={displayName(who)} back={back} />
      <div className="border-b border-line px-4 py-5">
        <div className="flex items-start justify-between gap-3">
          <Avatar person={who} size={72} />
          <div className="flex items-center gap-1.5">
            <a
              href={`${location.protocol}//${who.domain}/`}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex size-9.5 items-center justify-center rounded-full border border-line text-soft transition-colors hover:bg-sunken"
              aria-label={`Open ${who.domain}`}
              title={`Open ${who.domain}`}
            >
              <ExternalLink className="size-4" />
            </a>
            {who.self ? (
              <Link to="/settings" className="inline-flex h-9.5 items-center rounded-full border border-line px-4.5 text-sm font-medium hover:bg-sunken">
                Edit profile
              </Link>
            ) : !who.atoll ? null : (
              <>
                {who.following ? (
                  <Button busy={busy} onClick={unfollow} className="group min-w-28">
                    <span className="group-hover:hidden">{who.silent ? 'Following quietly' : 'Following'}</span>
                    <span className="hidden text-danger group-hover:inline">Unfollow</span>
                  </Button>
                ) : (
                  <Button variant="primary" busy={busy} onClick={() => follow(false)}>
                    Follow
                  </Button>
                )}
                <Menu
                  label="More"
                  items={[
                    who.following && who.silent
                      ? { label: 'Follow publicly', icon: <Globe />, onSelect: () => follow(false) }
                      : { label: 'Follow quietly', icon: <EyeOff />, onSelect: () => follow(true) },
                  ]}
                >
                  <Ellipsis className="size-5" />
                </Menu>
              </>
            )}
          </div>
        </div>
        <h2 className="mt-3 text-xl leading-tight font-bold tracking-tight">{displayName(who)}</h2>
        <div className="flex flex-wrap items-center gap-2 text-muted">
          @{who.domain}
          {who.follows_you && <Badge>Follows you</Badge>}
        </div>
        {who.summary && <p className="mt-3 whitespace-pre-wrap text-[15px]">{who.summary}</p>}
        {details.data && <DetailList details={details.data.details} domain={who.domain} own={who.self} />}
        {counts.data && <FollowNumbers domain={address} counts={counts.data} />}
        {who.moved_to && (
          <MovedNote name={displayName(who)}>
            <Link to={personPath(who.moved_to)} className="font-medium text-accent hover:underline">
              Go to {who.moved_to}
            </Link>
          </MovedNote>
        )}
        {who.last_error && who.following && (
          <ErrorNote className="mt-3">Their feed could not be read last time: {who.last_error}</ErrorNote>
        )}
      </div>

      {who.atoll && (
        <Tabs
          value={tab}
          onChange={setTab}
          options={[
            { value: 'posts', label: 'Posts' },
            { value: 'groups', label: 'Groups' },
          ]}
        />
      )}

      {!who.atoll ? (
        <Empty title="This is not an Atoll instance">
          {who.domain} answered, but it does not run Atoll, so there is nothing to follow. You can still reply to its pages by their address.
        </Empty>
      ) : posts.isLoading ? (
        <Loading />
      ) : list.length === 0 ? (
        tab === 'groups' ? (
          <Empty title="No posts in groups">Posts by {displayName(who)} in the groups you are both in appear here.</Empty>
        ) : (
          <Empty title="Nothing to show">{who.following ? 'They have not published anything you can see yet.' : 'They have not published anything public.'}</Empty>
        )
      ) : (
        <>
          {list.map((post) => (
            <PostCard key={post.url} post={post} />
          ))}
          <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
        </>
      )}
    </>
  )
}
