import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, Camera, Check, Copy, KeyRound, Trash2 } from 'lucide-react'
import { call, errorMessage, request, upload } from '../lib/api'
import { fullTime, plural, timeAgo } from '../lib/format'
import { useDiscovery } from '../lib/discovery'
import type { Credential, Credentials, CurationState, DiscoveryState, Profile } from '../lib/types'
import { releasesURL, useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey } from '../lib/webauthn'
import { DownloadProgress } from '../components/DownloadProgress'
import { Avatar, Button, Confirm, Dialog, ErrorNote, ExpBadge, Field, Input, Loading, PageHeader, Section, Textarea, useToast } from '../components/ui'

export function SettingsPage() {
  useEffect(() => {
    if (location.hash) document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  return (
    <>
      <PageHeader title="Settings" />
      <ProfileSection />
      <DiscoverySection />
      <AgentsSection />
      <PasskeysSection />
      <MoveSection />
      <SessionSection />
      <VersionNote />
    </>
  )
}

function ProfileSection() {
  const viewer = useViewer()
  const client = useQueryClient()
  const toast = useToast()
  const fileInput = useRef<HTMLInputElement>(null)
  const [name, setName] = useState(viewer.profile.name)
  const [summary, setSummary] = useState(viewer.profile.summary)
  const [showFollowing, setShowFollowing] = useState(!!viewer.profile.show_following)
  const [avatar, setAvatar] = useState<{ id: string; url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')

  const changed = name !== viewer.profile.name || summary !== viewer.profile.summary || showFollowing !== !!viewer.profile.show_following || avatar !== null
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call<Profile>('profile_update', { name: name.trim(), summary: summary.trim(), show_following: showFollowing, ...(avatar ? { avatar: avatar.id } : {}) })
      setAvatar(null)
      await Promise.all([client.invalidateQueries({ queryKey: ['session'] }), client.invalidateQueries({ queryKey: ['public'] })])
      toast('Profile saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const pick = async (file: File) => {
    setUploading(true)
    setError('')
    try {
      const media = await upload(file)
      setAvatar({ id: media.id!, url: media.url })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setUploading(false)
    }
  }

  return (
    <Section title="Profile" description="Shown on your site and to everyone who follows you.">
      <div className="flex items-start gap-5">
        <button type="button" onClick={() => fileInput.current?.click()} className="group relative shrink-0 rounded-full" aria-label="Change avatar" disabled={uploading}>
          <Avatar person={{ ...viewer.profile, avatar: avatar?.url ?? viewer.profile.avatar }} size={80} />
          <span className="absolute inset-0 flex items-center justify-center rounded-full bg-black/45 text-white opacity-0 transition-opacity group-hover:opacity-100">
            <Camera className="size-5" />
          </span>
        </button>
        <input
          ref={fileInput}
          type="file"
          hidden
          accept="image/jpeg,image/png,image/gif,image/webp"
          onChange={(event) => {
            if (event.target.files?.[0]) pick(event.target.files[0])
            event.target.value = ''
          }}
        />
        <div className="min-w-0 flex-1 space-y-4">
          <Field label="Name">
            <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={100} />
          </Field>
          <Field label="About you">
            <Textarea value={summary} onChange={(event) => setSummary(event.target.value)} rows={3} maxLength={500} />
          </Field>
          <label className="flex cursor-pointer items-start gap-3">
            <input type="checkbox" className="mt-1 accent-(--color-accent)" checked={showFollowing} onChange={(event) => setShowFollowing(event.target.checked)} />
            <span>
              <span className="block text-sm font-medium">Show who I follow</span>
              <span className="block text-[13px] text-muted">Otherwise others only see how many. People you follow quietly are never shown or counted.</span>
            </span>
          </label>
          <ErrorNote>{error}</ErrorNote>
          <Button variant="primary" busy={busy || uploading} disabled={!changed || !name.trim()} onClick={save}>
            Save profile
          </Button>
        </div>
      </div>
    </Section>
  )
}

function MoveSection() {
  const viewer = useViewer()
  const client = useQueryClient()
  const toast = useToast()
  const savedTo = viewer.profile.moved_to ?? ''
  const savedFrom = (viewer.profile.moved_from ?? []).join(', ')
  const [to, setTo] = useState(savedTo)
  const [from, setFrom] = useState(savedFrom)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      const saved = await call<Profile>('profile_update', { moved_to: to, moved_from: from.split(/[\s,]+/).filter(Boolean) })
      setTo(saved.moved_to ?? '')
      setFrom((saved.moved_from ?? []).join(', '))
      await Promise.all([client.invalidateQueries({ queryKey: ['session'] }), client.invalidateQueries({ queryKey: ['public'] })])
      toast('Saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section
      title="Moving to another domain"
      description="Your followers are told once both domains say so, and can then follow the new one. Nothing is carried over, and the old domain keeps working."
    >
      <div className="space-y-4">
        <Field label="Moved to" hint="Set this on the old domain.">
          <Input value={to} onChange={(event) => setTo(event.target.value)} placeholder="new.example" autoCapitalize="none" spellCheck={false} inputMode="url" />
        </Field>
        <Field label="Moved from" hint="Set this on the new domain, to confirm the move.">
          <Input value={from} onChange={(event) => setFrom(event.target.value)} placeholder="old.example" autoCapitalize="none" spellCheck={false} inputMode="url" />
        </Field>
        <ErrorNote>{error}</ErrorNote>
        <Button variant="primary" busy={busy} disabled={to.trim() === savedTo && from.trim() === savedFrom} onClick={save}>
          Save
        </Button>
      </div>
    </Section>
  )
}

function TimelineInstructions() {
  const client = useQueryClient()
  const toast = useToast()
  const curation = useQuery({ queryKey: ['curation'], queryFn: () => call<CurationState>('curation_get') })
  const [instructions, setInstructions] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [error, setError] = useState('')

  const state = curation.data
  const value = instructions ?? state?.instructions ?? ''

  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call('curation_instructions_set', { instructions: value })
      await client.invalidateQueries({ queryKey: ['curation'] })
      setInstructions(null)
      toast('Instructions saved')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mt-6 border-t border-line pt-5">
      <h3 className="text-sm font-semibold">Timeline instructions</h3>
      <p className="mt-1 text-sm text-muted">
        Tell your agent, in your own words, how you want your timeline arranged. It reads this every time it goes through your timeline.
      </p>
      <div className="mt-4">
        {!state ? (
          curation.isError ? <ErrorNote>{errorMessage(curation.error)}</ErrorNote> : <Loading />
        ) : (
          <>
            <Textarea
              value={value}
              onChange={(event) => setInstructions(event.target.value)}
              rows={5}
              maxLength={8000}
              placeholder={'For example: Highlight posts from close friends and anything about sailing. Fold local news I have likely seen. Gather posts about the same event.'}
            />
            <ErrorNote className="mt-3">{error}</ErrorNote>
            <div className="mt-3 flex flex-wrap items-center gap-3">
              <Button variant="primary" busy={busy} disabled={value === state.instructions} onClick={save}>
                Save instructions
              </Button>
              <Button variant="ghost" onClick={() => setClearing(true)}>
                Reset the timeline
              </Button>
            </div>
            <p className="mt-4 text-[13px] text-muted">
              {state.reviewed_until ? (
                <>
                  Your agent last went through the timeline <span title={fullTime(state.reviewed_until)}>{timeAgo(state.reviewed_until)}</span>
                  {state.unreviewed > 0 ? `; ${plural(state.unreviewed, 'post')} since then.` : ' and is up to date.'}
                </>
              ) : (
                'No agent has gone through your timeline yet.'
              )}
              {state.feedback.length > 0 && <> You gave {plural(state.feedback.length, 'piece', 'pieces')} of “more / less like this” feedback it has not taken in yet.</>}
            </p>
            <Confirm
              open={clearing}
              onClose={() => setClearing(false)}
              title="Reset the timeline?"
              action="Reset"
              onConfirm={async () => {
                await call('curation_clear')
                await Promise.all([client.invalidateQueries({ queryKey: ['timeline'] }), client.invalidateQueries({ queryKey: ['curation'] })])
                toast('Timeline reset')
              }}
            >
              Everything your agent highlighted, folded, gathered or put in Currents is removed, and “For you” goes back to time order. Your instructions are kept.
            </Confirm>
          </>
        )}
      </div>
    </div>
  )
}

function DiscoverySection() {
  const client = useQueryClient()
  const discovery = useDiscovery()
  const [busy, setBusy] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const [error, setError] = useState('')
  const set = async (enabled: boolean) => {
    client.setQueryData(['discovery'], await call<DiscoveryState>('discovery_set', { enabled }))
  }
  const state = discovery.data
  return (
    <Section
      title="Discovery"
      badge={<ExpBadge />}
      description="Find posts about any topic, from anyone. Instances that take part keep an index of public posts together: all of your public posts can be found through it, and your server keeps a share of it."
    >
      {!state ? (
        discovery.isError ? <ErrorNote>{errorMessage(discovery.error)}</ErrorNote> : <Loading />
      ) : state.enabled ? (
        <>
          <p className="text-[13px] text-muted">
            {state.ready
              ? `${plural(state.own, 'post')} of yours in the index, ${plural(state.kept, 'post')} kept here for others, ${plural(state.instances, 'other instance')} known.`
              : 'Getting ready: the model that understands what posts are about is being downloaded.'}
          </p>
          {!state.ready && <DownloadProgress state={state} />}
          {state.networks?.map((n) => (
            <p key={n.id} className="mt-1 text-[13px] break-words text-muted">
              Index {n.id}: {n.model}, {n.cells} cells, {n.trained}.
            </p>
          ))}
          <Button className="mt-3" onClick={() => setLeaving(true)}>
            Switch off
          </Button>
        </>
      ) : (
        <>
          <Button
            variant="primary"
            busy={busy}
            onClick={async () => {
              setBusy(true)
              setError('')
              try {
                await set(true)
              } catch (err) {
                setError(errorMessage(err))
              } finally {
                setBusy(false)
              }
            }}
          >
            Switch on
          </Button>
          <p className="mt-3 text-[13px] text-muted">Needs about 240 MB of disk, and about 300 MB of memory while it is working.</p>
          <ErrorNote className="mt-3">{error}</ErrorNote>
        </>
      )}
      <Confirm open={leaving} onClose={() => setLeaving(false)} title="Switch off discovery?" action="Switch off" onConfirm={() => set(false)}>
        You can no longer search for posts beyond the people you follow. Yours drop out of the index within a week.
      </Confirm>
    </Section>
  )
}

function CopyButton({ value }: { value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <Button
      size="sm"
      onClick={async () => {
        await navigator.clipboard?.writeText(value)
        setCopied(true)
        setTimeout(() => setCopied(false), 1600)
      }}
    >
      {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
      {copied ? 'Copied' : 'Copy'}
    </Button>
  )
}

// What the owner pastes to an agent: everything it needs to connect, the
// token included, so there is nothing else to configure.
function agentText(domain: string, created: { token: string; mcp_url: string; api_url: string }): string {
  const header = `Authorization: Bearer ${created.token}`
  return `Connect to my Atoll instance, ${domain}: my account on a decentralized social network, where you act as me.

MCP server (Streamable HTTP): ${created.mcp_url}
HTTP API: POST ${created.api_url}{operation} with a JSON body; the operations are the MCP tools.
Authenticate every request with this header: ${header}

In Claude Code, add it with:
claude mcp add --transport http atoll ${created.mcp_url} --header "${header}"`
}

function CredentialRow({ item, icon, onDelete }: { item: Credential; icon: React.ReactNode; onDelete?: () => void }) {
  return (
    <div className="flex items-center gap-3 py-2.5">
      <span className="flex size-9 shrink-0 items-center justify-center rounded-full bg-sunken text-soft">{icon}</span>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{item.name}</div>
        <div className="truncate text-[13px] text-muted">
          Added {timeAgo(item.created_at)}
          {item.last_used ? ` · last used ${timeAgo(item.last_used)}` : ' · never used'}
        </div>
      </div>
      {onDelete && (
        <Button size="sm" variant="ghost" onClick={onDelete} aria-label={`Remove ${item.name}`}>
          <Trash2 className="size-4" />
        </Button>
      )}
    </div>
  )
}

function useCredentials() {
  return useQuery({ queryKey: ['credentials'], queryFn: () => request<Credentials>('GET', '/api/auth/credentials') })
}

function AgentsSection() {
  const viewer = useViewer()
  const client = useQueryClient()
  const credentials = useCredentials()
  const [naming, setNaming] = useState(false)
  const [name, setName] = useState('')
  const [created, setCreated] = useState<{ token: string; mcp_url: string; api_url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<Credential | null>(null)

  const create = async () => {
    setBusy(true)
    setError('')
    try {
      const out = await request<{ token: string; mcp_url: string; api_url: string }>('POST', '/api/auth/tokens', { name: name.trim() })
      setCreated(out)
      setName('')
      await client.invalidateQueries({ queryKey: ['credentials'] })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }
  const close = () => {
    setNaming(false)
    setCreated(null)
  }

  const data = credentials.data
  const text = created ? agentText(viewer.domain, created) : ''
  return (
    <section id="agents" className="scroll-mt-14 border-b border-line px-4 py-6 sm:px-6">
      <div className="flex items-center justify-between gap-3">
        <h2 className="flex items-center gap-2 text-[15px] font-semibold">
          <Bot className="size-4.5 text-accent" /> Agents <ExpBadge />
        </h2>
        <Button size="sm" onClick={() => setNaming(true)}>
          Connect an agent
        </Button>
      </div>
      <p className="mt-1 text-sm text-muted">
        Everything you can do here, an agent can do for you over MCP: publish, read and arrange your timeline, manage groups, import your history. Connecting one gives you a short text to paste to it.
      </p>
      {!data ? (
        <Loading />
      ) : data.tokens.length === 0 ? (
        <p className="mt-4 text-[13px] text-muted">No agent is connected yet.</p>
      ) : (
        <div className="mt-3 divide-y divide-line">
          {data.tokens.map((token) => (
            <CredentialRow key={token.id} item={token} icon={<Bot className="size-4" />} onDelete={() => setRemoving(token)} />
          ))}
        </div>
      )}

      <TimelineInstructions />

      <Dialog open={naming} onClose={close} title={created ? 'Paste this to your agent' : 'Connect an agent'} wide={!!created}>
        {created ? (
          <>
            <p className="mb-3 text-sm text-soft">It holds a key that lets the agent do everything you can do here. It is shown only this once.</p>
            <pre className="max-h-72 overflow-auto rounded-xl border border-line bg-sunken px-3.5 py-3 font-mono text-[12.5px] leading-relaxed whitespace-pre-wrap break-all">{text}</pre>
            <div className="mt-5 flex justify-end gap-2">
              <CopyButton value={text} />
              <Button variant="primary" onClick={close}>
                Done
              </Button>
            </div>
          </>
        ) : (
          <>
            <Field label="Which agent is it for?" hint="So you can tell it apart here, and remove its access later.">
              <Input value={name} onChange={(event) => setName(event.target.value)} placeholder="Claude Code on my laptop" autoFocus maxLength={100} onKeyDown={(event) => event.key === 'Enter' && name.trim() && create()} />
            </Field>
            <ErrorNote className="mt-3">{error}</ErrorNote>
            <div className="mt-5 flex justify-end gap-2">
              <Button onClick={close}>Cancel</Button>
              <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={create}>
                Continue
              </Button>
            </div>
          </>
        )}
      </Dialog>
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title={`Disconnect ${removing?.name ?? ''}?`}
        action="Disconnect"
        onConfirm={async () => {
          await request('DELETE', '/api/auth/tokens/' + encodeURIComponent(removing!.id))
          await client.invalidateQueries({ queryKey: ['credentials'] })
        }}
      >
        Its key stops working at once.
      </Confirm>
    </section>
  )
}

function PasskeysSection() {
  const client = useQueryClient()
  const toast = useToast()
  const credentials = useCredentials()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<Credential | null>(null)
  const passkeys = credentials.data?.passkeys ?? []

  const add = async () => {
    setBusy(true)
    setError('')
    try {
      await registerPasskey({ label: `Passkey added ${new Date().toLocaleDateString('en', { month: 'short', day: 'numeric', year: 'numeric' })}` })
      await client.invalidateQueries({ queryKey: ['credentials'] })
      toast('Passkey added')
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section title="Passkeys" description="You sign in with a passkey: no password to leak. Add one for each device you use, so losing a device does not lock you out.">
      {!credentials.data ? (
        <Loading />
      ) : (
        <>
          {passkeys.length === 0 ? (
            <p className="text-sm text-muted">No passkey yet. Without one, signing in again needs a setup link from the server.</p>
          ) : (
            <div className="divide-y divide-line">
              {passkeys.map((passkey) => (
                <CredentialRow key={passkey.id} item={passkey} icon={<KeyRound className="size-4" />} onDelete={passkeys.length > 1 ? () => setRemoving(passkey) : undefined} />
              ))}
            </div>
          )}
          <ErrorNote className="mt-3">{error}</ErrorNote>
          <Button className="mt-3" busy={busy} disabled={!passkeysSupported()} onClick={add}>
            Add a passkey
          </Button>
        </>
      )}
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title="Remove this passkey?"
        action="Remove passkey"
        onConfirm={async () => {
          await request('DELETE', '/api/auth/passkeys/' + encodeURIComponent(removing!.id))
          await client.invalidateQueries({ queryKey: ['credentials'] })
        }}
      >
        The device that holds it can no longer sign in here.
      </Confirm>
    </Section>
  )
}

function VersionNote() {
  const { version, update } = useViewer()
  return (
    <p className="px-4 py-5 text-[13px] text-muted sm:px-6">
      Atoll {version}.{' '}
      <a href={releasesURL} target="_blank" rel="noopener noreferrer" className={update ? 'font-medium text-accent hover:underline' : 'hover:text-ink hover:underline'}>
        {update ? `Version ${update} is available` : 'What’s new'}
      </a>
    </p>
  )
}

function SessionSection() {
  const [busy, setBusy] = useState(false)
  const signOut = async () => {
    setBusy(true)
    try {
      await request('POST', '/api/auth/logout')
    } finally {
      // A full load drops everything the interface held about the owner.
      window.location.href = '/'
    }
  }
  return (
    <Section title="Session">
      <Button busy={busy} onClick={signOut}>
        Sign out
      </Button>
    </Section>
  )
}
