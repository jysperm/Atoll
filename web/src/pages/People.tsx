import { useCallback, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, CircleAlert, Ellipsis, ExternalLink, EyeOff, Globe, Users } from 'lucide-react'
import { ApiError, call, errorMessage, useRefresh } from '../lib/api'
import { displayName, personPath, profileURL } from '../lib/format'
import { t } from '../lib/i18n'
import { useOpenPost } from '../lib/side'
import { useTab } from '../lib/tab'
import type { Collection, Connection, FollowCounts, Person, PersonProfile, PostList } from '../lib/types'
import { CollectionShelf } from '../components/Collections'
import { Composer } from '../components/Composer'
import { DetailList } from '../components/Details'
import { DomainInput } from '../components/DomainInput'
import { FollowNumbers } from '../components/Follows'
import { LoadMore } from '../components/Layout'
import { OwnAsk } from '../components/OwnAsk'
import { PostCard } from '../components/PostCard'
import { Summary } from '../components/Summary'
import { AskButton, Avatar, Badge, Button, Dialog, Empty, ErrorNote, IconButton, Loading, Menu, MovedNote, PageHeader, PersonLine, Segmented, Tabs, useToast } from '../components/ui'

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
      <PageHeader title={t.nav.people} />
      <div className="border-b border-line px-4 py-4">
        <div className="flex gap-2">
          <DomainInput
            label={t.people.findPlaceholder}
            hideLabel
            placeholder={t.people.findPlaceholder}
            value={domain}
            onChange={setDomain}
            onPick={(person) => navigate(personPath(person.domain))}
            onEnter={find}
          />
          <Button variant="primary" onClick={find} disabled={!cleanDomain(domain)}>
            {t.people.find}
          </Button>
        </div>
      </div>
      <div className="border-b border-line px-4 py-2">
        <Segmented
          value={tab}
          onChange={(next) => setParams(next === 'followers' ? { tab: next } : {}, { replace: true })}
          options={[
            { value: 'following', label: t.people.following },
            { value: 'followers', label: t.people.followers },
          ]}
        />
      </div>
      {list.isLoading ? (
        <Loading />
      ) : list.isError ? (
        <ErrorNote className="m-4">{errorMessage(list.error)}</ErrorNote>
      ) : people.length === 0 ? (
        <Empty title={tab === 'following' ? t.people.noFollowing : t.people.noFollowers} icon={<Users className="size-5" />}>
          {tab === 'following'
            ? t.people.noFollowingText
            : t.people.noFollowersText}
        </Empty>
      ) : (
        people.map((person) => (
          <Link key={person.domain} to={personPath(person.domain)} className="flex items-center gap-2 border-b border-line px-4 py-3 transition-colors hover:bg-sunken/60">
            <div className="min-w-0 flex-1">
              <PersonLine person={person} />
            </div>
            <div className="flex max-w-[55%] shrink-0 flex-wrap items-center justify-end gap-x-2 gap-y-1">
              {person.last_error && (
                <span title={t.people.feedError(person.last_error)} className="text-danger">
                  <CircleAlert className="size-4.5" />
                </span>
              )}
              {person.moved_to && <Badge tone="accent">{t.people.moved}</Badge>}
              {tab === 'following' && person.silent && <Badge>{t.people.quietly}</Badge>}
              {tab === 'following' && person.follows_you && <Badge>{t.people.followsYou}</Badge>}
              {tab === 'followers' && person.following && <Badge tone="accent">{t.people.youFollow}</Badge>}
            </div>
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
    queryFn: () => call<PersonProfile>('person_details', { domain: address }),
    enabled: !!person.data?.atoll,
    retry: false,
  })
  const collections = useQuery({
    queryKey: ['collections', 'person', address],
    queryFn: () => call<{ collections: Collection[] }>('person_collections', { domain: address }).then((r) => r.collections),
    enabled: !!person.data?.atoll,
    retry: false,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = posts
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])

  const back = (
    <IconButton label={t.common.back} className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate('/people'))}>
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
        <PageHeader title={domain || t.people.person} back={back} />
        <Empty title={unreachable ? t.people.unreachable(domain) : t.people.nobody}>
          {unreachable ? t.people.unreachableText : errorMessage(person.error ?? new Error(t.people.enterDomain))}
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
      toast(silent ? t.people.nowFollowingQuietly(displayName(who)) : t.people.nowFollowing(displayName(who)))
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
      toast(t.people.unfollowed(displayName(who)))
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
              href={profileURL(who)}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex size-9.5 shrink-0 items-center justify-center rounded-full border border-line text-soft transition-colors hover:bg-sunken"
              aria-label={t.people.openSite(who.domain)}
              title={t.people.openSite(who.domain)}
            >
              <ExternalLink className="size-4" />
            </a>
            {who.self ? (
              <>
                <OwnAsk />
                <Link to="/settings" className="inline-flex h-9.5 items-center rounded-full border border-line px-4.5 text-sm font-medium hover:bg-sunken">
                  {t.people.editProfile}
                </Link>
              </>
            ) : !who.atoll ? null : (
              <>
                {details.data?.agent_answers && <AskAgent person={who} note={details.data.agent_note} />}
                {who.following ? (
                  <Button busy={busy} onClick={unfollow} className="group min-w-28">
                    <span className="group-hover:hidden">{who.silent ? t.people.youFollowQuietly : t.people.youFollow}</span>
                    <span className="hidden text-danger group-hover:inline">{t.people.unfollow}</span>
                  </Button>
                ) : (
                  <Button variant="primary" busy={busy} onClick={() => follow(false)}>
                    {t.people.follow}
                  </Button>
                )}
                <Menu
                  label={t.common.more}
                  items={[
                    who.following && who.silent
                      ? { label: t.people.followPublicly, icon: <Globe />, onSelect: () => follow(false) }
                      : { label: t.people.followQuietly, icon: <EyeOff />, onSelect: () => follow(true) },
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
          {who.follows_you && <Badge>{t.people.followsYou}</Badge>}
        </div>
        <Summary of={who} className="mt-3" />
        {details.data && <DetailList details={details.data.details} domain={who.domain} own={who.self} />}
        {counts.data && <FollowNumbers domain={address} counts={counts.data} />}
        {who.moved_to && (
          <MovedNote name={displayName(who)}>
            <Link to={personPath(who.moved_to)} className="font-medium text-accent hover:underline">
              {t.people.goTo(who.moved_to)}
            </Link>
          </MovedNote>
        )}
        {who.last_error && who.following && (
          <ErrorNote className="mt-3">{t.people.feedErrorLast(who.last_error)}</ErrorNote>
        )}
      </div>

      <CollectionShelf collections={collections.data} inset="px-4" className="pt-3.5" />
      {who.atoll && (
        <Tabs
          value={tab}
          onChange={setTab}
          options={[
            { value: 'posts', label: t.people.posts },
            { value: 'groups', label: t.people.groups },
          ]}
        />
      )}

      {!who.atoll ? (
        <Empty title={t.people.notOnAtoll}>{t.people.notOnAtollText(who.domain)}</Empty>
      ) : posts.isLoading ? (
        <Loading />
      ) : list.length === 0 ? (
        tab === 'groups' ? (
          <Empty title={t.people.noGroupPosts}>{t.people.noGroupPostsShared(displayName(who))}</Empty>
        ) : (
          <Empty title={t.people.nothingToShow}>{who.following ? t.people.nothingVisible : t.people.nothingPublic}</Empty>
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

// AskAgent starts a post for someone alone that asks their agent.
function AskAgent({ person, note }: { person: Person; note?: string }) {
  const open = useOpenPost()
  const [asking, setAsking] = useState(false)
  return (
    <>
      <AskButton name={displayName(person)} note={note} onClick={() => setAsking(true)} />
      <Dialog open={asking} onClose={() => setAsking(false)} title={t.ask.person(displayName(person))} wide>
        {note && <p className="text-sm text-muted [overflow-wrap:anywhere]">{note}</p>}
        <Composer
          start={{ key: `ask:${person.domain}`, content: `@${person.domain} `, audience: 'direct', to: person.domain, agents: 'ask' }}
          compact
          autoFocus
          onDone={(post) => {
            setAsking(false)
            open(post.url)
          }}
        />
      </Dialog>
    </>
  )
}
