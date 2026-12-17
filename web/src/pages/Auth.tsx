import { useState } from 'react'
import { Link, Navigate, useNavigate, useSearchParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { Fingerprint } from 'lucide-react'
import { errorMessage, request } from '../lib/api'
import { useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey, signInWithPasskey } from '../lib/webauthn'
import { Panel } from '../components/Layout'
import { Button, ErrorNote, Field, Input } from '../components/ui'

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

  if (viewer.owner) return <Navigate to="/timeline" replace />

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
  return (
    <Panel title="Sign in" subtitle={<>Only the owner of <b className="font-semibold text-ink">{viewer.domain}</b> signs in here.</>}>
      <SignIn onDone={() => navigate(next, { replace: true })} />
      <Link to={viewer.profilePath} className="mt-4 block text-center text-sm text-muted hover:text-ink">
        Back to the site
      </Link>
    </Panel>
  )
}
