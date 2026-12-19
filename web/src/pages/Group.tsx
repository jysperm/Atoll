import { useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, Ellipsis, Globe, ImagePlus, Link2, Lock, Pencil, Settings, Trash2, UserPlus } from 'lucide-react'
import { ApiError, call, errorMessage, upload, useRefresh } from '../lib/api'
import { cx, displayName, groupPath, personPath, plural, urlAt } from '../lib/format'
import type { Connection, Group, GroupMember, PostList } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Composer } from '../components/Composer'
import { GroupIcon } from '../components/GroupIcon'
import { PostCard } from '../components/PostCard'
import { Avatar, Badge, Button, Confirm, Dialog, Empty, ErrorNote, Field, IconButton, Input, Loading, Menu, PageHeader, PersonLine, useToast } from '../components/ui'
import { describeGroup, GroupForm, useGroupPosts } from './Groups'

interface PublicGroup {
  group: Group
  posts: PostList['posts']
  next?: string
}

export function GroupPage({ about = false }: { about?: boolean }) {
  const viewer = useViewer()
  const navigate = useNavigate()
  const params = useParams()
  const url = urlAt(viewer.baseURL, 'groups', params.slug ?? '', params.domain)

  const back = (
    <IconButton label="Back" className="-ml-2" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate(viewer.owner ? '/groups' : viewer.profilePath))}>
      <ArrowLeft className="size-5" />
    </IconButton>
  )
  return viewer.owner ? <OwnerGroup key={url} url={url} about={about} back={back} /> : <VisitorGroup slug={params.slug ?? ''} back={back} />
}

function GroupHeader({ group, children }: { group: Group; children?: React.ReactNode }) {
  const viewer = useViewer()
  const members = (group.members ?? []).filter((m) => m.status === 'active').length
  return (
    <div className="border-b border-line px-4 py-5">
      <div className="flex items-start gap-4">
        <GroupIcon group={group} size={64} />
        <div className="min-w-0 flex-1">
          <h2 className="text-xl leading-tight font-bold tracking-tight">{group.name}</h2>
          <div className="mt-0.5 text-sm text-muted">
            Run by {group.mine && viewer.owner ? 'you' : displayName(group.owner)}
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
        <Empty title="No posts yet">Nothing has been posted in this group.</Empty>
      ) : (
        posts.map((post) => <PostCard key={post.url} post={post} />)
      )}
    </>
  )
}

function OwnerGroup({ url, about, back }: { url: string; about: boolean; back: React.ReactNode }) {
  const viewer = useViewer()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const fileInput = useRef<HTMLInputElement>(null)
  const [inviting, setInviting] = useState(false)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const [busy, setBusy] = useState(false)

  const detail = useQuery({ queryKey: ['group', 'detail', url], queryFn: () => call<Group>('group_get', { url }), enabled: !!url, retry: false })
  const group = detail.data
  const inside = !!group && (group.mine || group.status === 'active')

  const posts = useGroupPosts(url, inside && !about)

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

  const members = group.members ?? []
  const waiting = members.filter((m) => m.status === 'requested').length

  // Someone who is not a member has nothing to read here, so they see what
  // the group is and how to join.
  if (inside && !about) {
    return (
      <>
        <PageHeader title={group.name} back={back}>
          <Link
            to={groupPath(url, viewer.baseURL, true)}
            aria-label={group.mine ? 'Group settings and members' : 'About this group'}
            title={group.mine ? 'Group settings and members' : 'About this group'}
            className="relative inline-flex size-8.5 items-center justify-center rounded-full text-muted transition-colors hover:bg-sunken hover:text-ink"
          >
            <Settings className="size-4.5" />
            {group.mine && waiting > 0 && <span className="absolute top-1 right-1 size-2 rounded-full bg-accent" />}
          </Link>
        </PageHeader>
        <p className="border-b border-line px-4 py-2.5 text-sm text-muted">{describeGroup(group)}</p>
        <div className="border-b border-line">
          <Composer group={{ url: group.url, name: group.name }} />
        </div>
        {posts.isLoading ? (
          <Loading />
        ) : posts.isError ? (
          <ErrorNote className="m-4">{errorMessage(posts.error)}</ErrorNote>
        ) : posts.list.length === 0 ? (
          <Empty title="Nothing posted yet">Be the first to post in {group.name}.</Empty>
        ) : (
          <>
            {posts.list.map((post) => (
              <PostCard key={post.url} post={{ ...post, group: undefined }} />
            ))}
            {posts.more}
          </>
        )}
      </>
    )
  }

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

      {inside || members.length > 0 ? (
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
  const [highlight, setHighlight] = useState(-1)
  const [dismissed, setDismissed] = useState(false)
  // Shares the People page's cache: suggestions come only from those the owner follows.
  const following = useQuery({
    queryKey: ['person', 'following'],
    queryFn: () => call<{ people: Connection[] }>('following_list'),
  })
  const suggestions = matchFollowing(following.data?.people ?? [], group, domain)
  const open = !dismissed && suggestions.length > 0

  const type = (value: string) => {
    setDomain(value)
    setHighlight(-1)
    setDismissed(false)
  }
  const pick = (person: Connection) => {
    setDomain(person.domain)
    setHighlight(-1)
    setDismissed(true)
  }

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

  const onKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (open && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
      event.preventDefault()
      const step = event.key === 'ArrowDown' ? 1 : -1
      // -1 is the text itself, so stepping past either end comes back to it.
      setHighlight((i) => ((i + 1 + step + suggestions.length + 1) % (suggestions.length + 1)) - 1)
      return
    }
    if (open && event.key === 'Escape') {
      // Closes only the suggestions, not the dialog around them.
      event.stopPropagation()
      setDismissed(true)
      return
    }
    if (event.key !== 'Enter') return
    if (open && highlight >= 0) {
      event.preventDefault()
      pick(suggestions[highlight])
    } else if (domain.trim()) {
      invite()
    }
  }

  return (
    <Dialog open onClose={onClose} title={`Invite to ${group.name}`}>
      <Field label="Their domain" hint={open ? undefined : 'They get a notification on their own instance and become a member once they accept.'}>
        <Input
          value={domain}
          onChange={(event) => type(event.target.value)}
          onKeyDown={onKeyDown}
          placeholder="alice.example"
          autoFocus
          autoCapitalize="none"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          role="combobox"
          aria-expanded={open}
          aria-controls="invite-suggestions"
          aria-activedescendant={open && highlight >= 0 ? `invite-suggestion-${highlight}` : undefined}
        />
      </Field>
      {open && (
        // Inline rather than floating: on phones the keyboard moves the visible
        // part of the page, and a floating list lost track of the field.
        <div id="invite-suggestions" role="listbox" aria-label="People you follow" className="mt-1.5 overflow-hidden rounded-xl border border-line py-1">
          {suggestions.map((person, i) => (
            <button
              key={person.domain}
              id={`invite-suggestion-${i}`}
              type="button"
              role="option"
              aria-selected={i === highlight}
              tabIndex={-1}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => pick(person)}
              onMouseEnter={() => setHighlight(i)}
              className={cx('flex w-full items-center gap-2.5 px-3.5 py-2 text-left text-sm transition-colors', i === highlight && 'bg-sunken')}
            >
              <Avatar person={person} size={28} />
              <span className="min-w-0 flex-1 truncate">
                <span className="font-medium">{displayName(person)}</span> <span className="text-muted">@{person.domain}</span>
              </span>
            </button>
          ))}
        </div>
      )}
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

// matchFollowing suggests people the owner follows whose domain or name
// contains what has been typed, leaving out anyone already in the group.
// Domains that start with it come first; four fit above a phone's keyboard.
function matchFollowing(people: Connection[], group: Group, typed: string): Connection[] {
  const query = typed.trim().replace(/^@/, '').toLowerCase()
  if (!query) return []
  const taken = new Set([group.owner.domain, ...(group.members ?? []).map((m) => m.domain)])
  const found = people.filter(
    (p) => !p.self && !taken.has(p.domain) && (p.domain.toLowerCase().includes(query) || (p.name ?? '').toLowerCase().includes(query)),
  )
  if (found.length === 1 && found[0].domain === query) return []
  const rank = (p: Connection) => (p.domain.toLowerCase().startsWith(query) ? 0 : 1)
  return found.sort((a, b) => rank(a) - rank(b)).slice(0, 4)
}
