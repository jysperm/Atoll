import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Globe, Lock, Plus, UsersRound } from 'lucide-react'
import { call, errorMessage, useRefresh } from '../lib/api'
import { displayName, groupPath, tint } from '../lib/format'
import type { Group } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { Badge, Button, Choices, Dialog, Empty, ErrorNote, Field, Input, Loading, PageHeader, Textarea, useToast } from '../components/ui'

export function GroupIcon({ group, size = 44 }: { group: Pick<Group, 'name' | 'icon' | 'url'>; size?: number }) {
  if (group.icon) {
    return <img src={group.icon} alt="" style={{ width: size, height: size }} className="shrink-0 rounded-2xl bg-sunken object-cover" />
  }
  return (
    <span
      aria-hidden
      style={{ width: size, height: size, background: tint(group.url), fontSize: size * 0.42 }}
      className="inline-flex shrink-0 items-center justify-center rounded-2xl font-semibold text-white"
    >
      {(group.name.match(/\p{L}|\p{N}/u)?.[0] ?? '#').toUpperCase()}
    </span>
  )
}

export function GroupsPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const [creating, setCreating] = useState(false)
  const [address, setAddress] = useState('')
  const groups = useQuery({ queryKey: ['group', 'list'], queryFn: () => call<{ groups: Group[] }>('group_list') })

  const all = groups.data?.groups ?? []
  const invitations = all.filter((g) => g.status === 'invited')
  const requested = all.filter((g) => g.status === 'requested')
  const joined = all.filter((g) => g.mine || g.status === 'active')

  const answer = async (group: Group, accept: boolean) => {
    try {
      await call(accept ? 'group_join' : 'group_leave', { url: group.url })
      await refresh('group', 'session', 'notifications')
      toast(accept ? `You joined ${group.name}` : 'Invitation declined')
    } catch (err) {
      toast(errorMessage(err))
    }
  }

  const open = () => {
    const url = address.trim()
    if (url) navigate(groupPath(url, viewer.baseURL))
  }

  return (
    <>
      <PageHeader title="Groups">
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
          {invitations.length > 0 && (
            <section className="border-b border-line bg-accent-soft/40">
              <h2 className="px-4 pt-3.5 text-[13px] font-semibold tracking-wide text-accent uppercase">Invitations</h2>
              {invitations.map((group) => (
                <div key={group.url} className="flex items-center gap-3 px-4 py-3">
                  <GroupIcon group={group} />
                  <Link to={groupPath(group.url, viewer.baseURL)} className="min-w-0 flex-1">
                    <div className="truncate font-medium">{group.name}</div>
                    <div className="truncate text-[13px] text-muted">Invited by {displayName(group.owner)}</div>
                  </Link>
                  <Button size="sm" variant="ghost" onClick={() => answer(group, false)}>
                    Decline
                  </Button>
                  <Button size="sm" variant="primary" onClick={() => answer(group, true)}>
                    Join
                  </Button>
                </div>
              ))}
            </section>
          )}

          {joined.length === 0 && invitations.length === 0 && requested.length === 0 ? (
            <Empty title="No groups yet" icon={<UsersRound className="size-5" />}>
              A group is a shared space run by one person. Start one, or open a group by its address below.
            </Empty>
          ) : (
            [...joined, ...requested].map((group) => (
              <Link key={group.url} to={groupPath(group.url, viewer.baseURL)} className="flex items-center gap-3 border-b border-line px-4 py-3.5 transition-colors hover:bg-sunken/60">
                <GroupIcon group={group} />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="truncate font-medium">{group.name}</span>
                    {group.visibility === 'private' ? <Lock className="size-3.5 shrink-0 text-muted" /> : <Globe className="size-3.5 shrink-0 text-muted" />}
                  </div>
                  <div className="truncate text-[13px] text-muted">{group.mine ? 'Run by you' : `Run by ${displayName(group.owner)}`}</div>
                </div>
                {group.status === 'requested' && <Badge>Request sent</Badge>}
              </Link>
            ))
          )}

          <div className="px-4 py-5">
            <Field label="Open a group by its address" hint="Paste the address someone shared with you to see the group or ask to join.">
              <div className="flex gap-2">
                <Input
                  value={address}
                  onChange={(event) => setAddress(event.target.value)}
                  onKeyDown={(event) => event.key === 'Enter' && open()}
                  placeholder="https://alice.example/g/reef-divers"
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

      {creating && <GroupForm onClose={() => setCreating(false)} onSaved={(group) => navigate(groupPath(group.url, viewer.baseURL))} />}
    </>
  )
}

export function GroupForm({ group, onClose, onSaved }: { group?: Group; onClose: () => void; onSaved: (group: Group) => void }) {
  const refresh = useRefresh()
  const [name, setName] = useState(group?.name ?? '')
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
      const input = { name: name.trim(), summary: summary.trim(), visibility, join, members_public: membersPublic }
      const saved = group ? await call<Group>('group_update', { url: group.url, ...input }) : await call<Group>('group_create', input)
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
              { value: 'private', label: 'Members only', hint: 'Only members can read what is posted in the group.' },
              { value: 'public', label: 'Anyone', hint: 'Posts in the group are public. Only members can post.' },
            ]}
          />
        </div>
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
        <label className="flex cursor-pointer items-start gap-3">
          <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={membersPublic} onChange={(event) => setMembersPublic(event.target.checked)} />
          <span>
            <span className="block text-sm font-medium">Show the member list to everyone</span>
            <span className="block text-[13px] text-muted">Otherwise only members can see who else is in the group.</span>
          </span>
        </label>
        <ErrorNote>{error}</ErrorNote>
        <div className="flex justify-end gap-2 pt-1">
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={save}>
            {group ? 'Save' : 'Create group'}
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
