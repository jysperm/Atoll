import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, Camera, Check, Copy, KeyRound, Trash2 } from 'lucide-react'
import { call, errorMessage, request, upload } from '../lib/api'
import { fullTime, plural, timeAgo } from '../lib/format'
import type { Credential, Credentials, CurationState, Profile } from '../lib/types'
import { useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey } from '../lib/webauthn'
import { Avatar, Button, Confirm, Dialog, ErrorNote, Field, Input, Loading, PageHeader, Section, Textarea, useToast } from '../components/ui'

export function SettingsPage() {
  useEffect(() => {
    if (location.hash) document.getElementById(location.hash.slice(1))?.scrollIntoView()
  }, [])
  return (
    <>
      <PageHeader title="Settings" />
      <ProfileSection />
      <TimelineSection />
      <AgentsSection />
      <PasskeysSection />
      <SessionSection />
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
  const [avatar, setAvatar] = useState<{ id: string; url: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [error, setError] = useState('')

  const changed = name !== viewer.profile.name || summary !== viewer.profile.summary || avatar !== null
  const save = async () => {
    setBusy(true)
    setError('')
    try {
      await call<Profile>('profile_update', { name: name.trim(), summary: summary.trim(), ...(avatar ? { avatar: avatar.id } : {}) })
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
          <Field label="Domain" hint="Your identity on Atoll. It is set when the instance starts.">
            <Input value={viewer.domain} readOnly className="text-muted" />
          </Field>
          <ErrorNote>{error}</ErrorNote>
          <Button variant="primary" busy={busy || uploading} disabled={!changed || !name.trim()} onClick={save}>
            Save profile
          </Button>
        </div>
      </div>
    </Section>
  )
}

function TimelineSection() {
  const client = useQueryClient()
  const toast = useToast()
  const curation = useQuery({ queryKey: ['curation'], queryFn: () => call<CurationState>('curation_get') })
  const [instructions, setInstructions] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [error, setError] = useState('')

  if (!curation.data) return <Section title="Timeline">{curation.isError ? <ErrorNote>{errorMessage(curation.error)}</ErrorNote> : <Loading />}</Section>
  const state = curation.data
  const value = instructions ?? state.instructions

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
    <Section
      title="Timeline"
      description="Tell your agent, in your own words, how you want your timeline arranged. It reads this every time it goes through your timeline."
    >
      <Textarea
        value={value}
        onChange={(event) => setInstructions(event.target.value)}
        rows={5}
        maxLength={8000}
        placeholder={'For example: Highlight posts from close friends and anything about sailing. Fold reposts of news I have likely seen. Group posts about the same event.'}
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
        Every highlight, fold and grouping your agent made is removed, and “For you” goes back to plain time order. Your instructions are kept.
      </Confirm>
    </Section>
  )
}

function CopyField({ value, mono = true }: { value: string; mono?: boolean }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-center gap-2 rounded-xl border border-line bg-sunken py-1.5 pr-1.5 pl-3.5">
      <code className={`min-w-0 flex-1 truncate text-[13px] ${mono ? 'font-mono' : ''}`}>{value}</code>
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
    </div>
  )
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
  const client = useQueryClient()
  const credentials = useCredentials()
  const [naming, setNaming] = useState(false)
  const [name, setName] = useState('')
  const [created, setCreated] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [removing, setRemoving] = useState<Credential | null>(null)

  const create = async () => {
    setBusy(true)
    setError('')
    try {
      const out = await request<{ token: string }>('POST', '/api/auth/tokens', { name: name.trim() })
      setCreated(out.token)
      setName('')
      await client.invalidateQueries({ queryKey: ['credentials'] })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  const data = credentials.data
  return (
    <section id="agents" className="scroll-mt-14 border-b border-line px-4 py-6 sm:px-6">
      <h2 className="flex items-center gap-2 text-[15px] font-semibold">
        <Bot className="size-4.5 text-accent" /> Agents
      </h2>
      <p className="mt-1 text-sm text-muted">
        Everything you can do here, an agent can do for you over MCP: publish, read and arrange your timeline, manage groups, import your history.
      </p>
      {!data ? (
        <Loading />
      ) : (
        <div className="mt-4 space-y-5">
          <div>
            <div className="mb-1.5 text-[13px] font-medium text-soft">MCP server address</div>
            <CopyField value={data.mcp_url} />
            <p className="mt-2 text-[13px] text-muted">
              Add it to your agent as a remote MCP server. The first time it connects, it sends you here to approve it. In Claude Code:
            </p>
            <div className="mt-2">
              <CopyField value={`claude mcp add --transport http atoll ${data.mcp_url}`} />
            </div>
          </div>

          <div>
            <div className="flex items-center justify-between">
              <div className="text-[13px] font-medium text-soft">Access</div>
              <Button size="sm" onClick={() => setNaming(true)}>
                New access token
              </Button>
            </div>
            {data.tokens.length === 0 ? (
              <p className="mt-2 text-[13px] text-muted">Nothing has access yet. Agents you approve and tokens you create are listed here.</p>
            ) : (
              <div className="mt-1 divide-y divide-line">
                {data.tokens.map((token) => (
                  <CredentialRow key={token.id} item={token} icon={token.kind === 'personal' ? <KeyRound className="size-4" /> : <Bot className="size-4" />} onDelete={() => setRemoving(token)} />
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      <Dialog
        open={naming}
        onClose={() => {
          setNaming(false)
          setCreated('')
        }}
        title={created ? 'Your new access token' : 'New access token'}
      >
        {created ? (
          <>
            <p className="mb-3 text-sm text-soft">Copy it now. It is not shown again, and it gives full access to this instance.</p>
            <CopyField value={created} />
            <p className="mt-3 text-[13px] text-muted">
              Send it as <code className="font-mono">Authorization: Bearer …</code> to the MCP address or to <code className="font-mono">/api</code>.
            </p>
            <div className="mt-5 flex justify-end">
              <Button
                variant="primary"
                onClick={() => {
                  setNaming(false)
                  setCreated('')
                }}
              >
                Done
              </Button>
            </div>
          </>
        ) : (
          <>
            <Field label="What is it for?" hint="For agents and scripts that cannot use the sign-in flow.">
              <Input value={name} onChange={(event) => setName(event.target.value)} placeholder="Import script" autoFocus maxLength={100} onKeyDown={(event) => event.key === 'Enter' && name.trim() && create()} />
            </Field>
            <ErrorNote className="mt-3">{error}</ErrorNote>
            <div className="mt-5 flex justify-end gap-2">
              <Button onClick={() => setNaming(false)}>Cancel</Button>
              <Button variant="primary" busy={busy} disabled={!name.trim()} onClick={create}>
                Create token
              </Button>
            </div>
          </>
        )}
      </Dialog>
      <Confirm
        open={!!removing}
        onClose={() => setRemoving(null)}
        title={`Remove access for ${removing?.name ?? ''}?`}
        action="Remove access"
        onConfirm={async () => {
          await request('DELETE', '/api/auth/tokens/' + encodeURIComponent(removing!.id))
          await client.invalidateQueries({ queryKey: ['credentials'] })
        }}
      >
        Whatever uses it stops working at once.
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
