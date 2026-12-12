import { useCallback, useRef, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, Ellipsis, Globe, ImagePlus, Link2, Lock, Pencil, Trash2, UserPlus } from 'lucide-react'
import { ApiError, call, errorMessage, upload, useRefresh } from '../lib/api'
import { displayName, personPath, plural } from '../lib/format'
import type { Group, GroupMember, PostList } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Composer } from '../components/Composer'
import { LoadMore } from '../components/Layout'
import { PostCard } from '../components/PostCard'
import { Badge, Button, Confirm, Dialog, Empty, ErrorNote, Field, IconButton, Input, Loading, Menu, PageHeader, PersonLine, Segmented, useToast } from '../components/ui'
import { GroupForm, GroupIcon } from './Groups'

interface PublicGroup {
  group: Group
  posts: PostList['posts']
  next?: string
}

export function GroupPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const params = useParams()
  const [search] = useSearchParams()
  const url = params.slug ? `${viewer.baseURL}/g/${params.slug}` : (search.get('url') ?? '')

  const back = (
    <IconButton label="Back" className="-ml-2" onClick={() => navigate(viewer.owner ? '/groups' : '/')}>
      <ArrowLeft className="size-5" />
    </IconButton>
  )
  return viewer.owner ? <OwnerGroup url={url} back={back} /> : <VisitorGroup slug={params.slug ?? ''} back={back} />
}

function GroupHeader({ group, children }: { group: Group; children?: React.ReactNode }) {
  const members = (group.members ?? []).filter((m) => m.status === 'active').length
  return (
    <div className="border-b border-line px-4 py-5">
      <div className="flex items-start gap-4">
        <GroupIcon group={group} size={64} />
        <div className="min-w-0 flex-1">
          <h2 className="text-xl leading-tight font-bold tracking-tight">{group.name}</h2>
          <div className="mt-0.5 text-sm text-muted">
            Run by {group.mine ? 'you' : displayName(group.owner)}
            {members > 0 && <> · {plural(members, 'member')}</>}
          </div>
          <div className="mt-2 flex flex-wrap gap-1.5">
            <Badge>
              {group.visibility === 'private' ? <Lock className="size-3" /> : <Globe className="size-3" />}
              {group.visibility === 'private' ? 'Members only' : 'Public'}
            </Badge>
            <Badge>{group.join === 'request' ? 'Open to requests' : 'By invitation'}</Badge>
          </div>
        </div>
      </div>
      {group.summary && <p className="mt-3 whitespace-pre-wrap text-[15px]">{group.summary}</p>}
      {children && <div className="mt-4 flex flex-wrap items-center gap-2">{children}</div>}
    </div>
  )
}

function VisitorGroup({ slug, back }: { slug: string; back: React.ReactNode }) {
  const group = useQuery({
    queryKey: ['public', 'group', slug],
    queryFn: () => call<PublicGroup>('public_group', { slug }),
    retry: false,
  })
  if (group.isLoading) return <Loading />
  if (!group.data) {
    return (
      <>
        <PageHeader title="Group" back={back} />
        <Empty title="This group is not available" icon={<Lock className="size-5" />}>
          It may be private, or it no longer exists.
        </Empty>
      </>
    )
  }
  const { posts } = group.data
  return (
    <>
      <PageHeader title={group.data.group.name} back={back} />
      <GroupHeader group={group.data.group} />
      {posts.length === 0 ? (
        <Empty title={group.data.group.visibility === 'private' ? 'Members only' : 'No posts yet'}>
          {group.data.group.visibility === 'private' ? 'What is posted here is only shown to the group’s members.' : 'Nothing has been posted in this group.'}
        </Empty>
      ) : (
        posts.map((post) => <PostCard key={post.id} post={post} />)
      )}
    </>
  )
}

function OwnerGroup({ url, back }: { url: string; back: React.ReactNode }) {
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const fileInput = useRef<HTMLInputElement>(null)
  const [tab, setTab] = useState<'posts' | 'members'>('posts')
  const [inviting, setInviting] = useState(false)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const [busy, setBusy] = useState(false)

  const detail = useQuery({ queryKey: ['group', 'detail', url], queryFn: () => call<Group>('group_get', { url }), enabled: !!url, retry: false })
  const group = detail.data
  const inside = !!group && (group.mine || group.status === 'active')

  const posts = useInfiniteQuery({
    queryKey: ['timeline', 'group', url],
    queryFn: ({ pageParam }) => call<PostList>('group_posts', { url, before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled: inside,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = posts
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])

  if (detail.isLoading) {
    return (
      <>
        <PageHeader title="Group" back={back} />
        <Loading />
      </>
    )
  }
  if (!group) {
    const missing = detail.error instanceof ApiError && detail.error.status === 404
    return (
      <>
        <PageHeader title="Group" back={back} />
        {missing || !detail.error ? <Empty title="No group at this address">Check the address and try again.</Empty> : <ErrorNote className="m-4">{errorMessage(detail.error)}</ErrorNote>}
      </>
    )
  }

  const act = async (op: string, done: string) => {
    setBusy(true)
    try {
      await call(op, { url })
      await refresh('group', 'timeline', 'session', 'notifications')
      toast(done)
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const setIcon = async (file: File) => {
    try {
      const media = await upload(file)
      await call('group_update', { url, icon: media.id })
      await refresh('group')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  const list = posts.data?.pages.flatMap((page) => page.posts) ?? []
  const members = group.members ?? []
  const waiting = members.filter((m) => m.status === 'requested').length

  return (
    <>
      <PageHeader title={group.name} back={back}>
        <Menu
          label="Group options"
          items={[
            {
              label: 'Copy group address',
              icon: <Link2 />,
              onSelect: async () => {
                await navigator.clipboard?.writeText(group.url)
                toast('Address copied')
              },
            },
            group.mine && { label: 'Group settings', icon: <Pencil />, onSelect: () => setEditing(true) },
            group.mine && { label: 'Change icon', icon: <ImagePlus />, onSelect: () => fileInput.current?.click() },
            group.mine && { label: 'Delete group', icon: <Trash2 />, danger: true, onSelect: () => setDeleting(true) },
          ]}
        >
          <Ellipsis className="size-5" />
        </Menu>
      </PageHeader>
      <input
        ref={fileInput}
        type="file"
        hidden
        accept="image/jpeg,image/png,image/gif,image/webp"
        onChange={(event) => {
          if (event.target.files?.[0]) setIcon(event.target.files[0])
          event.target.value = ''
        }}
      />

      <GroupHeader group={group}>
        {group.mine ? (
          <Button variant="primary" onClick={() => setInviting(true)}>
            <UserPlus className="size-4" /> Invite
          </Button>
        ) : group.status === 'active' ? (
          <Button onClick={() => setLeaving(true)}>Leave group</Button>
        ) : group.status === 'invited' ? (
          <>
            <Button variant="primary" busy={busy} onClick={() => act('group_join', `You joined ${group.name}`)}>
              Accept invitation
            </Button>
            <Button busy={busy} onClick={() => act('group_leave', 'Invitation declined')}>
              Decline
            </Button>
          </>
        ) : group.status === 'requested' ? (
          <>
            <Badge tone="accent">Waiting for {displayName(group.owner)} to approve</Badge>
            <Button size="sm" variant="ghost" busy={busy} onClick={() => act('group_leave', 'Request withdrawn')}>
              Withdraw request
            </Button>
          </>
        ) : group.join === 'request' ? (
          <Button variant="primary" busy={busy} onClick={() => act('group_join', 'Request sent')}>
            Ask to join
          </Button>
        ) : (
          <span className="text-sm text-muted">Joining is by invitation from {displayName(group.owner)}.</span>
        )}
      </GroupHeader>

      {inside ? (
        <>
          <div className="flex items-center border-b border-line px-4 py-2">
            <Segmented
              value={tab}
              onChange={setTab}
              options={[
                { value: 'posts', label: 'Posts' },
                {
                  value: 'members',
                  label: (
                    <>
                      Members
                      {group.mine && waiting > 0 && <span className="flex h-4 min-w-4 items-center justify-center rounded-full bg-accent px-1 text-[10px] font-bold text-on-accent">{waiting}</span>}
                    </>
                  ),
                },
              ]}
            />
          </div>
          {tab === 'posts' ? (
            <>
              <div className="border-b border-line">
                <Composer group={{ url: group.url, name: group.name }} />
              </div>
              {posts.isLoading ? (
                <Loading />
              ) : list.length === 0 ? (
                <Empty title="Nothing posted yet">Be the first to post in {group.name}.</Empty>
              ) : (
                <>
                  {list.map((post) => (
                    <PostCard key={post.id} post={{ ...post, group: undefined }} />
                  ))}
                  <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />
                </>
              )}
            </>
          ) : (
            <Members group={group} />
          )}
        </>
      ) : members.length > 0 ? (
        <Members group={group} />
      ) : (
        <Empty title={group.visibility === 'private' ? 'Members only' : 'Join to take part'} icon={<Lock className="size-5" />}>
          {group.visibility === 'private' ? 'Posts and members are shown once you are a member.' : 'Members can post here once they have joined.'}
        </Empty>
      )}

      {inviting && <InviteDialog group={group} onClose={() => setInviting(false)} />}
      {editing && <GroupForm group={group} onClose={() => setEditing(false)} onSaved={() => toast('Group updated')} />}
      <Confirm
        open={deleting}
        onClose={() => setDeleting(false)}
        title={`Delete ${group.name}?`}
        action="Delete group"
        onConfirm={async () => {
          await call('group_delete', { url })
          await refresh('group', 'timeline')
          navigate('/groups')
        }}
      >
        The group ends for everyone. Members keep what they posted on their own instances, but stop seeing each other’s group posts.
      </Confirm>
      <Confirm
        open={leaving}
        onClose={() => setLeaving(false)}
        title={`Leave ${group.name}?`}
        action="Leave"
        onConfirm={async () => {
          await call('group_leave', { url })
          await refresh('group', 'timeline')
          navigate('/groups')
        }}
      >
        You stop receiving the group’s posts, and members stop receiving yours. You can be invited again later.
      </Confirm>
    </>
  )
}

function Members({ group }: { group: Group }) {
  const viewer = useViewer()
  const refresh = useRefresh()
  const toast = useToast()
  const members = group.members ?? []

  const set = async (member: GroupMember, action: 'approve' | 'reject' | 'remove') => {
    try {
      await call('group_member_set', { url: group.url, domain: member.domain, action })
      await refresh('group')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  if (members.length === 0) {
    return <Empty title="The member list is private">Only members can see who is in this group.</Empty>
  }
  return (
    <div>
      {members.map((member) => (
        <div key={member.domain} className="flex items-center gap-2 border-b border-line px-4 py-3">
          <Link to={member.domain === viewer.domain ? '/' : personPath(member.domain)} className="min-w-0 flex-1">
            <PersonLine person={member} />
          </Link>
          {member.domain === group.owner.domain && <Badge tone="accent">Owner</Badge>}
          {member.status === 'invited' && <Badge>Invited</Badge>}
          {group.mine && member.status === 'requested' && (
            <>
              <Button size="sm" variant="ghost" onClick={() => set(member, 'reject')}>
                Decline
              </Button>
              <Button size="sm" variant="primary" onClick={() => set(member, 'approve')}>
                Approve
              </Button>
            </>
          )}
          {group.mine && member.status !== 'requested' && member.domain !== group.owner.domain && (
            <Button size="sm" variant="ghost" onClick={() => set(member, 'remove')}>
              {member.status === 'invited' ? 'Cancel' : 'Remove'}
            </Button>
          )}
        </div>
      ))}
    </div>
  )
}

function InviteDialog({ group, onClose }: { group: Group; onClose: () => void }) {
  const refresh = useRefresh()
  const toast = useToast()
  const [domain, setDomain] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const invite = async () => {
    setBusy(true)
    setError('')
    try {
      await call('group_invite', { url: group.url, domain: domain.trim() })
      await refresh('group')
      toast(`Invitation sent to ${domain.trim()}`)
      onClose()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open onClose={onClose} title={`Invite to ${group.name}`}>
      <Field label="Their domain" hint="They get a notification on their own instance and become a member once they accept.">
        <Input
          value={domain}
          onChange={(event) => setDomain(event.target.value)}
          onKeyDown={(event) => event.key === 'Enter' && domain.trim() && invite()}
          placeholder="alice.example"
          autoFocus
          autoCapitalize="none"
          spellCheck={false}
        />
      </Field>
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <div className="mt-5 flex justify-end gap-2">
        <Button onClick={onClose}>Cancel</Button>
        <Button variant="primary" busy={busy} disabled={!domain.trim()} onClick={invite}>
          Send invitation
        </Button>
      </div>
    </Dialog>
  )
}
