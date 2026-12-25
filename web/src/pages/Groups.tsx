import { useCallback, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { ArrowLeft, Plus, UsersRound } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { cx, displayName, groupPath } from '../lib/format'
import { t } from '../lib/i18n'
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
  return t.groups.describe({ isPrivate: group.visibility === 'private', members, owner: group.mine ? undefined : displayName(group.owner) })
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
      <PageHeader title={t.nav.groups}>
        <Link to="/manage-groups" className="inline-flex h-8.5 items-center gap-1.5 rounded-full px-3 text-sm font-medium text-accent transition-colors hover:bg-accent-soft">
          {t.groups.manage}
          {invited > 0 && <span className="flex h-4.5 min-w-4.5 items-center justify-center rounded-full bg-accent px-1 text-[11px] font-semibold text-on-accent">{invited}</span>}
        </Link>
      </PageHeader>
      {groups.isLoading || posts.isLoading ? (
        <Loading />
      ) : groups.isError || posts.isError ? (
        <ErrorNote className="m-4">{errorMessage(groups.error ?? posts.error)}</ErrorNote>
      ) : joined.length === 0 ? (
        <Empty title={t.groups.empty} icon={<UsersRound className="size-5" />}>
          {t.groups.emptyText((text) => (
            <Link to="/manage-groups" className="text-accent hover:underline">
              {text}
            </Link>
          ))}
        </Empty>
      ) : (
        <>
          <div className="border-b border-line">
            <Composer groups={choices} />
          </div>
          {posts.list.length === 0 && <Empty title={t.groups.nothingPosted}>{t.groups.firstToWrite}</Empty>}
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
      if (!accept) toast(group.status === 'requested' ? t.groups.requestWithdrawn : t.groups.invitationDeclined)
      else toast(result?.status === 'active' ? t.groups.joined(group.name) : t.groups.waitingFor(displayName(group.owner)))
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
    else toast(t.groups.notAnAddress)
  }

  return (
    <>
      <PageHeader
        title={t.groups.manageTitle}
        back={
          <IconButton label={t.common.back} className="-ml-2" onClick={() => navigate('/groups')}>
            <ArrowLeft className="size-5" />
          </IconButton>
        }
      >
        <Button size="sm" variant="primary" onClick={() => setCreating(true)}>
          <Plus className="size-4" /> {t.groups.new}
        </Button>
      </PageHeader>

      {groups.isLoading ? (
        <Loading />
      ) : groups.isError ? (
        <ErrorNote className="m-4">{errorMessage(groups.error)}</ErrorNote>
      ) : (
        <>
          {invitations.map((group) => (
            <GroupRow key={group.url} group={group} note={t.groups.invitedYou(displayName(group.owner))} highlight>
              <Button size="sm" onClick={() => answer(group, false)}>
                {t.groups.decline}
              </Button>
              <Button size="sm" variant="primary" busy={answering === group.url} onClick={() => answer(group, true)}>
                {t.groups.join}
              </Button>
            </GroupRow>
          ))}
          {joined.map((group) => (
            <GroupRow key={group.url} group={group} note={describeGroup(group)}>
              <Link
                to={groupPath(group.url, viewer.baseURL, true)}
                className="inline-flex h-8 items-center rounded-full border border-line px-3.5 text-[13px] font-medium transition-colors hover:bg-sunken"
              >
                {group.mine ? t.groups.settings : t.groups.about}
              </Link>
            </GroupRow>
          ))}
          {requested.map((group) => (
            <GroupRow key={group.url} group={group} note={t.groups.asked}>
              <Button size="sm" onClick={() => answer(group, false)}>
                {t.groups.withdraw}
              </Button>
            </GroupRow>
          ))}
          {all.length === 0 && (
            <Empty title={t.groups.none} icon={<UsersRound className="size-5" />}>
              {t.groups.noneText}
            </Empty>
          )}

          <div className="px-4 py-5">
            <Field label={t.groups.openByAddress} hint={t.groups.openByAddressHint}>
              <div className="flex gap-2">
                <Input
                  value={address}
                  onChange={(event) => setAddress(event.target.value)}
                  onKeyDown={(event) => event.key === 'Enter' && open()}
                  placeholder="https://alice.example/groups/reef-divers"
                  inputMode="url"
                />
                <Button onClick={open} disabled={!address.trim()}>
                  {t.groups.open}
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
          {/* An invitation has two buttons beside it, and says who it is from. */}
          <span className={cx('text-sm text-muted', highlight ? 'line-clamp-2 sm:line-clamp-1' : 'block truncate')}>{note}</span>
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
    <Dialog open onClose={onClose} title={group ? t.groups.settingsTitle : t.groups.new} wide>
      <div className="space-y-4">
        <Field label={t.groups.name}>
          <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={100} autoFocus placeholder={t.groups.namePlaceholder} />
        </Field>
        {!group && (
          <Field label={t.groups.slug} hint={t.groups.slugHint(`${viewer.baseURL}/groups/${slug || '…'}`)}>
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
        <Field label={t.groups.summary}>
          <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} rows={2} maxLength={500} placeholder={t.groups.summaryPlaceholder} />
        </Field>
        <div>
          <div className="mb-1.5 text-[13px] font-medium text-soft">{t.groups.whoCanRead}</div>
          <Choices
            name="visibility"
            value={visibility}
            onChange={setVisibility}
            options={[
              { value: 'private', label: t.groups.membersOnly, hint: t.groups.privateHint },
              { value: 'public', label: t.groups.anyone, hint: t.groups.anyoneHint },
            ]}
          />
        </div>
        {visibility === 'public' && (
          <div>
            <div className="mb-1.5 text-[13px] font-medium text-soft">{t.groups.howToJoin}</div>
            <Choices
              name="join"
              value={join}
              onChange={setJoin}
              options={[
                { value: 'invite', label: t.groups.byInvitation, hint: t.groups.byInvitationHint },
                { value: 'request', label: t.groups.invitationOrRequest, hint: t.groups.invitationOrRequestHint },
              ]}
            />
          </div>
        )}
        {visibility === 'public' && (
          <label className="flex cursor-pointer items-start gap-3">
            <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={membersPublic} onChange={(event) => setMembersPublic(event.target.checked)} />
            <span>
              <span className="block text-sm font-medium">{t.groups.showMembers}</span>
              <span className="block text-[13px] text-muted">{t.groups.showMembersHint}</span>
            </span>
          </label>
        )}
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>{t.common.cancel}</Button>
          <Button variant="primary" busy={busy} disabled={!name.trim() || (!group && !slug)} onClick={save}>
            {group ? t.common.save : t.groups.create}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
