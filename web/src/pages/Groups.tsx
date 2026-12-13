import { useCallback, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, Plus, UsersRound } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, groupPath, plural } from '../lib/format'
import type { Group, PostList } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Composer } from '../components/Composer'
import { GroupIcon } from '../components/GroupIcon'
import { LoadMore } from '../components/Layout'
import { PostCard } from '../components/PostCard'
import { Button, Choices, Dialog, Empty, ErrorNote, Field, IconButton, Input, Loading, PageHeader, Textarea, useToast } from '../components/ui'

const inside = (group: Group) => group.mine || group.status === 'active'

function useGroups() {
  return useQuery({ queryKey: ['group', 'list'], queryFn: () => call<{ groups: Group[] }>('group_list') })
}

export function useGroupPosts(url: string | undefined, enabled = true) {
  const posts = useInfiniteQuery({
    queryKey: ['timeline', 'group', url ?? ''],
    queryFn: ({ pageParam }) => call<PostList>('group_posts', { url, before: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
    enabled,
  })
  const { fetchNextPage, hasNextPage, isFetchingNextPage } = posts
  const loadMore = useCallback(() => void fetchNextPage(), [fetchNextPage])
  return {
    ...posts,
    list: posts.data?.pages.flatMap((page) => page.posts) ?? [],
    more: <LoadMore hasMore={!!hasNextPage} loading={isFetchingNextPage} onLoad={loadMore} />,
  }
}

// describeGroup is the line under a group's name.
export function describeGroup(group: Group): string {
  const members = group.member_count ?? group.members?.filter((m) => m.status === 'active').length ?? 0
  return [group.visibility === 'private' ? 'Private group' : 'Public group', members > 0 && plural(members, 'member'), `run by ${group.mine ? 'you' : displayName(group.owner)}`]
    .filter(Boolean)
    .join(', ')
}

// What was posted in all of the owner's groups.
export function GroupsPage() {
  const groups = useGroups()
  const joined = (groups.data?.groups ?? []).filter(inside)
  const invited = (groups.data?.groups ?? []).filter((g) => g.status === 'invited').length
  const posts = useGroupPosts(undefined, joined.length > 0)
  // Writing starts in the group with the latest post.
  const latest = posts.list[0]?.group?.url
  const choices = [...joined].sort((a, b) => Number(b.url === latest) - Number(a.url === latest))

  return (
    <>
      <PageHeader title="Groups">
        <Link to="/manage-groups" className="inline-flex h-8.5 items-center gap-1.5 rounded-full px-3 text-sm font-medium text-accent transition-colors hover:bg-accent-soft">
          Manage
          {invited > 0 && <span className="flex h-4.5 min-w-4.5 items-center justify-center rounded-full bg-accent px-1 text-[11px] font-semibold text-on-accent">{invited}</span>}
        </Link>
      </PageHeader>
      {groups.isLoading || posts.isLoading ? (
        <Loading />
      ) : groups.isError || posts.isError ? (
        <ErrorNote className="m-4">{errorMessage(groups.error ?? posts.error)}</ErrorNote>
      ) : joined.length === 0 ? (
        <Empty title="You are not in a group yet" icon={<UsersRound className="size-5" />}>
          A group is a shared space run by one person. <Link to="/manage-groups" className="text-accent hover:underline">Start or join one</Link>, and what its members post shows up here.
        </Empty>
      ) : (
        <>
          <div className="border-b border-line">
            <Composer groups={choices} />
          </div>
          {posts.list.length === 0 && <Empty title="Nothing posted yet">Be the first to write to a group.</Empty>}
          {posts.list.map((post) => (
            <PostCard key={post.url} post={post} />
          ))}
          {posts.more}
        </>
      )}
    </>
  )
}

export function ManageGroupsPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const [creating, setCreating] = useState(false)
  const [answering, setAnswering] = useState('')
  const [address, setAddress] = useState('')
  const groups = useGroups()

  const all = groups.data?.groups ?? []
  const invitations = all.filter((g) => g.status === 'invited')
  const requested = all.filter((g) => g.status === 'requested')
  const joined = all.filter(inside)

  const answer = async (group: Group, accept: boolean) => {
    setAnswering(group.url)
    try {
      const result = await call<Group | null>(accept ? 'group_join' : 'group_leave', { url: group.url })
      await refresh('group', 'session', 'notifications', 'timeline')
      if (!accept) toast(group.status === 'requested' ? 'Request withdrawn' : 'Invitation declined')
      else toast(result?.status === 'active' ? `You joined ${group.name}` : `Waiting for ${displayName(group.owner)} to let you in`)
    } catch (err) {
      toast(errorMessage(err))
    } finally {
      setAnswering('')
    }
  }

  const open = () => {
    const url = address.trim()
    const path = groupPath(url, viewer.baseURL)
    if (path.startsWith('/')) navigate(path)
    else toast('That is not the address of a group.')
  }

  return (
    <>
      <PageHeader
        title="Manage groups"
        back={
          <IconButton label="Back" className="-ml-2" onClick={() => navigate('/groups')}>
            <ArrowLeft className="size-5" />
          </IconButton>
        }
      >
        <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
          <Plus className="size-4" /> New group
        </Button>
      </PageHeader>

      {groups.isLoading ? (
        <Loading />
      ) : groups.isError ? (
        <ErrorNote className="m-4">{errorMessage(groups.error)}</ErrorNote>
      ) : (
        <>
          {invitations.map((group) => (
            <GroupRow key={group.url} group={group} note={`${displayName(group.owner)} invited you`} highlight>
              <Button size="sm" onClick={() => answer(group, false)}>
                Decline
              </Button>
              <Button size="sm" variant="primary" busy={answering === group.url} onClick={() => answer(group, true)}>
                Join
              </Button>
            </GroupRow>
          ))}
          {joined.map((group) => (
            <GroupRow key={group.url} group={group} note={describeGroup(group)}>
              <Link
                to={groupPath(group.url, viewer.baseURL, true)}
                className="inline-flex h-8 items-center rounded-full border border-line px-3.5 text-[13px] font-medium transition-colors hover:bg-sunken"
              >
                {group.mine ? 'Settings' : 'About'}
              </Link>
            </GroupRow>
          ))}
          {requested.map((group) => (
            <GroupRow key={group.url} group={group} note="You asked to join">
              <Button size="sm" onClick={() => answer(group, false)}>
                Withdraw
              </Button>
            </GroupRow>
          ))}
          {all.length === 0 && (
            <Empty title="No groups yet" icon={<UsersRound className="size-5" />}>
              Start a group of your own, or open one by its address below.
            </Empty>
          )}

          <div className="px-4 py-5">
            <Field label="Open a group by its address" hint="Paste the address someone shared with you to see the group or ask to join.">
              <div className="flex gap-2">
                <Input
                  value={address}
                  onChange={(event) => setAddress(event.target.value)}
                  onKeyDown={(event) => event.key === 'Enter' && open()}
                  placeholder="https://alice.example/groups/reef-divers"
                  inputMode="url"
                />
                <Button onClick={open} disabled={!address.trim()}>
                  Open
                </Button>
              </div>
            </Field>
          </div>
        </>
      )}

      {creating && <GroupForm onClose={() => setCreating(false)} onSaved={(group) => navigate(groupPath(group.url, viewer.baseURL, true))} />}
    </>
  )
}

function GroupRow({ group, note, highlight, children }: { group: Group; note: string; highlight?: boolean; children: React.ReactNode }) {
  const viewer = useViewer()
  return (
    <div className={cx('flex items-center gap-3 border-b border-line px-4 py-3.5', highlight && 'bg-accent-soft/50')}>
      <Link to={groupPath(group.url, viewer.baseURL)} className="group flex min-w-0 flex-1 items-center gap-3">
        <GroupIcon group={group} />
        <span className="min-w-0 flex-1 leading-[21px]">
          <span className="block truncate font-semibold group-hover:underline">{group.name}</span>
          <span className="block truncate text-sm text-muted">{note}</span>
        </span>
      </Link>
      <span className="flex shrink-0 gap-2">{children}</span>
    </div>
  )
}

export function GroupForm({ group, onClose, onSaved }: { group?: Group; onClose: () => void; onSaved: (group: Group) => void }) {
  const viewer = useViewer()
  const refresh = useRefresh()
  const [name, setName] = useState(group?.name ?? '')
  const [slug, setSlug] = useState('')
  const [summary, setSummary] = useState(group?.summary ?? '')
  const [visibility, setVisibility] = useState<'private' | 'public'>(group?.visibility ?? 'private')
  const [join, setJoin] = useState<'invite' | 'request'>(group?.join ?? 'invite')
  const [membersPublic, setMembersPublic] = useState(group?.members_public ?? false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const input = { name: name.trim(), summary: summary.trim(), visibility, join: visibility === 'public' ? join : 'invite', members_public: visibility === 'public' && membersPublic }
      const saved = group ? await call<Group>('group_update', { url: group.url, ...input }) : await call<Group>('group_create', { slug, ...input })
      await refresh('group')
      onSaved(saved)
      onClose()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open onClose={onClose} title={group ? 'Group settings' : 'New group'} wide>
      <div className="space-y-4">
        <Field label="Name">
          <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={100} autoFocus placeholder="Reef Divers" />
        </Field>
        {!group && (
          <Field label="Slug" hint={`Lowercase letters, digits and hyphens. It is part of the group’s address, ${viewer.baseURL}/groups/${slug || '…'}, and cannot be changed later.`}>
            <Input
              value={slug}
              onChange={(event) => setSlug(event.target.value.toLowerCase().replace(/[\s_]+/g, '-').replace(/[^a-z0-9-]/g, ''))}
              maxLength={64}
              placeholder="reef-divers"
              autoCapitalize="none"
              spellCheck={false}
            />
          </Field>
        )}
        <Field label="About">
          <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} rows={2} maxLength={500} placeholder="What the group is for" />
        </Field>
        <div>
          <div className="mb-1.5 text-[13px] font-medium text-soft">Who can read it</div>
          <Choices
            name="visibility"
            value={visibility}
            onChange={setVisibility}
            options={[
              { value: 'private', label: 'Members only', hint: 'Only members can see the group and what is posted in it. People join by invitation.' },
              { value: 'public', label: 'Anyone', hint: 'Posts in the group are public. Only members can post.' },
            ]}
          />
        </div>
        {visibility === 'public' && (
          <div>
            <div className="mb-1.5 text-[13px] font-medium text-soft">How people join</div>
            <Choices
              name="join"
              value={join}
              onChange={setJoin}
              options={[
                { value: 'invite', label: 'By invitation', hint: 'You invite people by their domain.' },
                { value: 'request', label: 'Invitation or request', hint: 'People can also ask to join; you approve each request.' },
              ]}
            />
          </div>
        )}
        {visibility === 'public' && (
          <label className="flex cursor-pointer items-start gap-3">
            <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={membersPublic} onChange={(event) => setMembersPublic(event.target.checked)} />
            <span>
              <span className="block text-sm font-medium">Show the member list to everyone</span>
              <span className="block text-[13px] text-muted">Otherwise only members can see who else is in the group.</span>
            </span>
          </label>
        )}
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" busy={busy} disabled={!name.trim() || (!group && !slug)} onClick={save}>
            {group ? 'Save' : 'Create group'}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
