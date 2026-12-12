import { useEffect, useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Fingerprint, ShieldCheck } from 'lucide-react'
import { errorMessage, request } from '../lib/api'
import { useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey, signInWithPasskey } from '../lib/webauthn'
import { Panel } from '../components/Layout'
import { Button, ErrorNote, Field, Input, Loading } from '../components/ui'

// Only paths on this site are followed after signing in.
function safeNext(value: string | null, fallback: string): string {
  return value && value.startsWith('/') && !value.startsWith('//') ? value : fallback
}

// The first visit, through the one-time link the server printed: the owner
// names themselves and creates the passkey that will sign them in from now on.
export function SetupPage({ needed }: { needed: boolean }) {
  const viewer = useViewer()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [search] = useSearchParams()
  const token = search.get('token') ?? ''
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  if (viewer.owner) return <Navigate to="/home" replace />

  if (!token) {
    return (
      <Panel title={needed ? 'Almost there' : 'Set up a new passkey'} subtitle={`This is the Atoll instance for ${viewer.domain}.`}>
        <p className="text-sm text-soft">
          {needed ? 'It has not been set up yet. ' : ''}
          Setting up needs the one-time link the server prints when it starts. To get a fresh one, run this on the server:
        </p>
        <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll setup-link</pre>
        {!needed && (
          <Link to="/login" className="mt-4 block text-center text-sm text-accent hover:underline">
            Back to sign-in
          </Link>
        )}
      </Panel>
    )
  }

  const create = async () => {
    setBusy(true)
    setError('')
    try {
      await registerPasskey({ token, name: name.trim(), label: 'First passkey' })
      await client.invalidateQueries({ queryKey: ['session'] })
      navigate('/home', { replace: true })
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
      {viewer.dev && (
        <Button className="w-full" busy={busy === 'dev'} disabled={!!busy} onClick={() => run('dev', () => request('POST', '/api/auth/dev-login'))}>
          Sign in without a passkey (development mode)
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
  const next = safeNext(search.get('next'), '/home')
  if (viewer.owner) return <Navigate to={next} replace />
  return (
    <Panel title="Sign in" subtitle={<>Only the owner of <b className="font-semibold text-ink">{viewer.domain}</b> signs in here.</>}>
      <SignIn onDone={() => navigate(next, { replace: true })} />
      <Link to="/" className="mt-4 block text-center text-sm text-muted hover:text-ink">
        Back to the site
      </Link>
    </Panel>
  )
}

// The consent step of the OAuth flow an agent goes through to get access.
export function ConsentPage() {
  const viewer = useViewer()
  const [search] = useSearchParams()
  const [busy, setBusy] = useState('')
  const [error, setError] = useState('')
  const clientID = search.get('client_id') ?? ''
  const redirectURI = search.get('redirect_uri') ?? ''

  const client = useQuery({
    queryKey: ['oauth-client', clientID, redirectURI],
    queryFn: () => request<{ name: string; redirect_host: string }>('GET', '/api/oauth/client?' + new URLSearchParams({ client_id: clientID, redirect_uri: redirectURI })),
    enabled: viewer.owner,
    retry: false,
  })

  useEffect(() => {
    document.title = 'Approve access · Atoll'
  }, [])

  if (!viewer.owner) {
    return (
      <Panel title="Sign in to continue" subtitle="An application is asking for access to this Atoll instance.">
        <SignIn onDone={() => {}} />
      </Panel>
    )
  }

  const decide = async (approve: boolean) => {
    setBusy(approve ? 'approve' : 'deny')
    setError('')
    try {
      const out = await request<{ redirect: string }>('POST', '/api/oauth/authorize', {
        client_id: clientID,
        redirect_uri: redirectURI,
        state: search.get('state') ?? '',
        response_type: search.get('response_type') ?? 'code',
        code_challenge: search.get('code_challenge') ?? '',
        code_challenge_method: search.get('code_challenge_method') ?? '',
        approve,
      })
      window.location.href = out.redirect
    } catch (err) {
      setError(errorMessage(err))
      setBusy('')
    }
  }

  if (client.isLoading) {
    return (
      <Panel title="Approve access">
        <Loading />
      </Panel>
    )
  }
  if (!client.data) {
    return (
      <Panel title="This request cannot be approved">
        <ErrorNote>{errorMessage(client.error ?? new Error('The application did not identify itself.'))}</ErrorNote>
        <p className="mt-3 text-sm text-muted">Nothing was shared. Close this page and start again from the application.</p>
      </Panel>
    )
  }

  return (
    <Panel title="Approve access" subtitle={<><b className="font-semibold text-ink">{client.data.name}</b> wants to act for you on {viewer.domain}.</>}>
      <div className="flex gap-3 rounded-2xl bg-sunken p-3.5 text-sm text-soft">
        <ShieldCheck className="mt-0.5 size-5 shrink-0 text-accent" />
        <p>
          It will be able to do everything you can do here: read your timeline and restricted posts, publish and delete as you, follow people, and
          manage your groups. You can remove its access in Settings at any time.
        </p>
      </div>
      <p className="mt-3 text-[13px] text-muted">
        After you decide, you are sent back to <b className="font-medium text-soft">{client.data.redirect_host}</b>. Approve only if you started this yourself.
      </p>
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
