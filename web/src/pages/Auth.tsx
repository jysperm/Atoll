import { useEffect, useState } from 'react'
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Fingerprint, ShieldCheck } from 'lucide-react'
import { errorMessage, request } from '../lib/api'
import { useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey, signInWithPasskey } from '../lib/webauthn'
import { Panel } from '../components/Layout'
import { Button, ErrorNote, Field, Input, Loading, useTitle } from '../components/ui'

// Only paths on this site are followed after signing in.
function safeNext(value: string | null, fallback: string): string {
  return value && value.startsWith('/') && !value.startsWith('//') ? value : fallback
}

// Where the owner would sign in before any passkey exists. The site itself is
// shown to everyone all along; only the owner's way in waits for setup.
function NotSetUp() {
  const viewer = useViewer()
  return (
    <Panel title="Almost there" subtitle={`This is the Atoll instance for ${viewer.domain}.`}>
      <p className="text-sm text-soft">
        It has not been set up yet. Setting up needs the one-time link the server prints when it starts. To get a fresh one, run this on the server:
      </p>
      <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll setup-link</pre>
      <Link to={viewer.profilePath} className="mt-4 block text-center text-sm text-muted hover:text-ink">
        Back to the site
      </Link>
    </Panel>
  )
}

// The first visit, through the one-time link the server printed: the owner
// names themselves and creates the passkey that will sign them in from now on.
export function SetupPage() {
  const viewer = useViewer()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [search] = useSearchParams()
  const token = search.get('token') ?? ''
  // A name an agent already set is kept unless the owner changes it. Without
  // one the profile shows the domain, which is no name to suggest.
  const [name, setName] = useState(viewer.profile.name !== viewer.domain ? viewer.profile.name : '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  if (viewer.owner) return <Navigate to="/timeline" replace />

  if (!token) {
    if (viewer.setup) return <NotSetUp />
    return (
      <Panel title="Set up a new passkey" subtitle={`This is the Atoll instance for ${viewer.domain}.`}>
        <p className="text-sm text-soft">Setting up needs the one-time link the server prints when it starts. To get a fresh one, run this on the server:</p>
        <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll setup-link</pre>
        <Link to="/login" className="mt-4 block text-center text-sm text-accent hover:underline">
          Back to sign-in
        </Link>
      </Panel>
    )
  }

  const create = async () => {
    setBusy(true)
    setError('')
    try {
      await registerPasskey({ token, name: name.trim(), label: 'First passkey' })
      await client.invalidateQueries({ queryKey: ['session'] })
      navigate('/timeline', { replace: true })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Panel title="Welcome to Atoll" subtitle={<>You are setting up <b className="font-semibold text-ink">{viewer.domain}</b>. This domain is who you are on the network.</>}>
      <div className="space-y-4">
        <Field label="Your name" hint="Shown next to what you publish. You can change it later.">
          <Input value={name} onChange={(event) => setName(event.target.value)} placeholder="Alice" autoFocus maxLength={100} />
        </Field>
        <ErrorNote>{error}</ErrorNote>
        {!passkeysSupported() && <ErrorNote>This browser does not support passkeys. Open the link in a current browser.</ErrorNote>}
        <Button variant="primary" className="w-full" busy={busy} disabled={!name.trim() || !passkeysSupported()} onClick={create}>
          <Fingerprint className="size-4" /> Create a passkey
        </Button>
        <p className="text-center text-[13px] text-muted">
          A passkey stays on your device and replaces a password. Your device will ask for your fingerprint, face or screen lock.
        </p>
      </div>
    </Panel>
  )
}

function SignIn({ onDone }: { onDone: () => void }) {
  const viewer = useViewer()
  const client = useQueryClient()
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')

  const run = async (kind: string, action: () => Promise<unknown>) => {
    setBusy(kind)
    setError('')
    try {
      await action()
      await client.invalidateQueries({ queryKey: ['session'] })
      onDone()
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy('')
    }
  }

  return (
    <div className="space-y-3">
      <ErrorNote>{error}</ErrorNote>
      <Button variant="primary" className="w-full" busy={busy === 'passkey'} disabled={!passkeysSupported() || !!busy} onClick={() => run('passkey', signInWithPasskey)}>
        <Fingerprint className="size-4" /> Sign in with a passkey
      </Button>
      {viewer.noAuth && (
        <Button className="w-full" busy={busy === 'debug'} disabled={!!busy} onClick={() => run('debug', () => request('POST', '/api/auth/debug-login'))}>
          Sign in without a passkey (debug mode)
        </Button>
      )}
      <p className="pt-1 text-center text-[13px] text-muted">
        Lost your passkey? <Link to="/setup" className="text-accent hover:underline">Set up a new one</Link> from the server.
      </p>
    </div>
  )
}

export function LoginPage() {
  const viewer = useViewer()
  const navigate = useNavigate()
  const [search] = useSearchParams()
  const next = safeNext(search.get('next'), '/timeline')
  if (viewer.owner) return <Navigate to={next} replace />
  if (viewer.setup) return <NotSetUp />
  return (
    <Panel title="Sign in" subtitle={<>Only the owner of <b className="font-semibold text-ink">{viewer.domain}</b> signs in here.</>}>
      <SignIn onDone={() => navigate(next, { replace: true })} />
      <Link to={viewer.profilePath} className="mt-4 block text-center text-sm text-muted hover:text-ink">
        Back to the site
      </Link>
    </Panel>
  )
}

// The consent step of OAuth, where an app the owner added a connector to (in
// Claude, ChatGPT and the like) asks to act for them. The server checks the
// request; this page passes its query on unchanged.
export function ConsentPage() {
  const viewer = useViewer()
  const query = useLocation().search.replace(/^\?/, '')
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  useTitle('Approve access')

  const asking = useQuery({
    queryKey: ['oauth-request', query],
    queryFn: () => request<AppRequest>('GET', '/api/oauth/request?' + query),
    enabled: viewer.owner,
    retry: false,
    staleTime: Infinity,
  })

  if (!viewer.owner) {
    return (
      <Panel title="Approve access" subtitle={<>An app is asking for access to <b className="font-semibold text-ink">{viewer.domain}</b>.</>}>
        {!viewer.setup && (
          <>
            <SignIn onDone={() => {}} />
            <div className="my-5 flex items-center gap-3 text-[13px] text-muted">
              <span className="h-px flex-1 bg-line" /> or on the server <span className="h-px flex-1 bg-line" />
            </div>
          </>
        )}
        <ApproveFromServer query={query} />
      </Panel>
    )
  }
  if (asking.isLoading) {
    return (
      <Panel title="Approve access">
        <Loading />
      </Panel>
    )
  }
  if (!asking.data) {
    return (
      <Panel title="This request cannot be approved">
        <ErrorNote>{errorMessage(asking.error)}</ErrorNote>
        <p className="mt-3 text-sm text-muted">Nothing was shared. Close this page and start again from the app.</p>
      </Panel>
    )
  }

  const decide = async (approve: boolean) => {
    setBusy(approve ? 'approve' : 'deny')
    setError('')
    try {
      const out = await request<{ redirect: string }>('POST', '/api/oauth/authorize', { query, approve })
      window.location.href = out.redirect
    } catch (err) {
      setError(errorMessage(err))
      setBusy('')
    }
  }

  const app = asking.data
  return (
    <Panel title="Approve access" subtitle={<><b className="font-semibold text-ink">{app.name}</b> wants to act for you on {viewer.domain}.</>}>
      <AccessWarning app={app} then="After you decide" />
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <div className="mt-5 flex gap-2">
        <Button className="flex-1" busy={busy === 'deny'} disabled={!!busy} onClick={() => decide(false)}>
          Deny
        </Button>
        <Button variant="primary" className="flex-1" busy={busy === 'approve'} disabled={!!busy} onClick={() => decide(true)}>
          Approve
        </Button>
      </div>
    </Panel>
  )
}

// Who is asking, as the server describes an authorization request.
interface AppRequest {
  name: string
  redirect: string
  local?: boolean
  described_at?: string
}

// What an app is given once approved, and where the browser goes back to,
// wherever the owner is asked to approve one.
function AccessWarning({ app, named, then }: { app: AppRequest; named?: boolean; then: string }) {
  return (
    <>
      <div className="flex gap-3 rounded-2xl bg-sunken p-3.5 text-sm text-soft">
        <ShieldCheck className="mt-0.5 size-5 shrink-0 text-accent" />
        <p>
          {named ? <b className="font-semibold text-ink">{app.name}</b> : 'It'} will be able to do everything you can do here: read your timeline and restricted posts,
          publish and delete as you, follow people and manage your groups. You can disconnect it in Settings at any time.
        </p>
      </div>
      <p className="mt-3 text-[13px] text-muted">
        {app.local ? (
          <>
            {then}, you go back to an app on this device, at <b className="font-medium text-soft">{app.redirect}</b>.
          </>
        ) : (
          <>
            {then}, you go back to <b className="font-medium text-soft">{app.redirect}</b>.
          </>
        )}
        {app.described_at && app.described_at !== app.redirect && <> The app is described at {app.described_at}.</>} Approve only if you started this yourself.
      </p>
    </>
  )
}

// With nobody signed in, the request waits under a code that whoever can run
// atoll on the server approves there: the only way before the first passkey
// exists, and one for an agent setting the instance up.
function ApproveFromServer({ query }: { query: string }) {
  const viewer = useViewer()
  const pending = useQuery({
    queryKey: ['oauth-pending', query],
    queryFn: () => request<AppRequest & { code: string; poll: string }>('POST', '/api/oauth/pending', { query }),
    retry: false,
    staleTime: Infinity,
  })
  const code = pending.data?.code
  const check = useQuery({
    queryKey: ['oauth-pending-check', code],
    queryFn: () => request<{ waiting?: boolean; redirect?: string }>('POST', '/api/oauth/pending/check', { code, poll: pending.data!.poll }),
    enabled: !!code,
    retry: false,
    refetchInterval: (q) => (q.state.error || q.state.data?.redirect ? false : 2000),
  })
  const redirect = check.data?.redirect
  useEffect(() => {
    if (redirect) window.location.href = redirect
  }, [redirect])

  if (pending.isLoading) return <Loading />
  if (!pending.data) {
    return (
      <>
        <ErrorNote>{errorMessage(pending.error)}</ErrorNote>
        <p className="mt-3 text-sm text-muted">Nothing was shared. Close this page and start again from the app.</p>
      </>
    )
  }
  return (
    <>
      {viewer.setup && <p className="mb-3 text-sm text-soft">This instance has no passkey yet, so the request is approved on the server.</p>}
      <AccessWarning app={pending.data} named then="Once it is approved" />
      <p className="mt-4 text-sm text-soft">To approve it, run this on the server:</p>
      <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll mcp approve {code}</pre>
      <p className="mt-3 text-[13px] text-muted">{redirect ? 'Approved. Going back to the app…' : 'The code works for 30 minutes. This page goes on by itself once it is approved.'}</p>
    </>
  )
}
