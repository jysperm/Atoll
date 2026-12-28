import { useEffect, useState } from 'react'
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Fingerprint, ShieldCheck } from 'lucide-react'
import { errorMessage, request } from '../lib/api'
import { language, switchLanguage, t, type Language } from '../lib/i18n'
import { useViewer } from '../lib/viewer'
import { passkeysSupported, registerPasskey, signInWithPasskey } from '../lib/webauthn'
import { LanguageSelect } from '../components/Language'
import { Panel } from '../components/Layout'
import { Button, ErrorNote, Field, Input, Loading } from '../components/ui'

// Only paths on this site are followed after signing in.
function safeNext(value: string | null, fallback: string): string {
  return value && value.startsWith('/') && !value.startsWith('//') ? value : fallback
}

// Where the owner would sign in before any passkey exists. The site itself is
// shown to everyone all along; only the owner's way in waits for setup.
function NotSetUp() {
  const viewer = useViewer()
  return (
    <Panel title={t.auth.almostThere} subtitle={viewer.domain}>
      <p className="text-sm text-soft">{t.auth.notSetUp}</p>
      <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll setup-link</pre>
      <Link to={viewer.profilePath} className="mt-4 block text-center text-sm text-muted hover:text-ink">
        {t.auth.backToSite}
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
  const [chosen, setChosen] = useState(language)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  if (viewer.owner) return <Navigate to="/timeline" replace />

  if (!token) {
    if (viewer.setup) return <NotSetUp />
    return (
      <Panel person={viewer.profile} title={t.auth.newPasskey} subtitle={viewer.domain}>
        <p className="text-sm text-soft">{t.auth.newPasskeyText}</p>
        <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll setup-link</pre>
        <Link to="/login" className="mt-4 block text-center text-sm text-accent hover:underline">
          {t.auth.backToSignIn}
        </Link>
      </Panel>
    )
  }

  // Without a reload, which would lose the name.
  const choose = async (next: Language) => {
    setError('')
    try {
      await switchLanguage(next)
      setChosen(next)
    } catch (err) {
      setError(errorMessage(err))
    }
  }

  const create = async () => {
    setBusy(true)
    setError('')
    try {
      await registerPasskey({ token, name: name.trim(), language: chosen, label: t.settings.firstPasskey })
      await client.invalidateQueries({ queryKey: ['session'] })
      navigate('/timeline', { replace: true })
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Panel title={t.auth.welcome} subtitle={t.auth.welcomeText(<Name>{viewer.domain}</Name>)}>
      <div className="space-y-4">
        <Field label={t.settings.language}>
          <LanguageSelect value={chosen} onChange={choose} className="w-full" />
        </Field>
        <Field label={t.auth.yourName} hint={t.auth.yourNameHint}>
          <Input value={name} onChange={(event) => setName(event.target.value)} placeholder={t.auth.yourNamePlaceholder} autoFocus maxLength={100} />
        </Field>
        <ErrorNote>{error}</ErrorNote>
        {!passkeysSupported() && <ErrorNote>{t.auth.unsupported}</ErrorNote>}
        <Button variant="primary" className="w-full" busy={busy} disabled={!name.trim() || !passkeysSupported()} onClick={create}>
          <Fingerprint className="size-4" /> {t.auth.create}
        </Button>
        <p className="text-center text-[13px] text-muted">{t.auth.passkeyText}</p>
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
        <Fingerprint className="size-4" /> {t.auth.withPasskey}
      </Button>
      {viewer.noAuth && (
        <Button className="w-full" busy={busy === 'debug'} disabled={!!busy} onClick={() => run('debug', () => request('POST', '/api/auth/debug-login'))}>
          {t.auth.withoutPasskey}
        </Button>
      )}
      <p className="pt-1 text-center text-[13px] text-muted">
        {t.auth.lostPasskey((text) => (
          <Link to="/setup" className="text-accent hover:underline">
            {text}
          </Link>
        ))}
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
    <Panel person={viewer.profile} title={t.auth.signIn} subtitle={viewer.domain}>
      <SignIn onDone={() => navigate(next, { replace: true })} />
      <Link to={viewer.profilePath} className="mt-4 block text-center text-sm text-muted hover:text-ink">
        {t.auth.backToSite}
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

  const asking = useQuery({
    queryKey: ['oauth-request', query],
    queryFn: () => request<AppRequest>('GET', '/api/oauth/request?' + query),
    enabled: viewer.owner,
    retry: false,
    staleTime: Infinity,
  })

  if (!viewer.owner) {
    return (
      <Panel person={viewer.profile} title={t.auth.approveTitle} subtitle={t.auth.appAsking(<Name>{viewer.domain}</Name>)}>
        {!viewer.setup && (
          <>
            <SignIn onDone={() => {}} />
            <div className="my-5 flex items-center gap-3 text-[13px] text-muted">
              <span className="h-px flex-1 bg-line" /> {t.auth.orOnServer} <span className="h-px flex-1 bg-line" />
            </div>
          </>
        )}
        <ApproveFromServer query={query} />
      </Panel>
    )
  }
  if (asking.isLoading) {
    return (
      <Panel person={viewer.profile} title={t.auth.approveTitle}>
        <Loading />
      </Panel>
    )
  }
  if (!asking.data) {
    return (
      <Panel person={viewer.profile} title={t.auth.cannotApprove}>
        <ErrorNote>{errorMessage(asking.error)}</ErrorNote>
        <p className="mt-3 text-sm text-muted">{t.auth.nothingShared}</p>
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
    <Panel person={viewer.profile} title={t.auth.approveTitle} subtitle={t.auth.wantsToAct(<Name>{app.name}</Name>, viewer.domain)}>
      <AccessWarning app={app} />
      <ErrorNote className="mt-3">{error}</ErrorNote>
      <div className="mt-5 flex gap-2">
        <Button className="flex-1" busy={busy === 'deny'} disabled={!!busy} onClick={() => decide(false)}>
          {t.auth.deny}
        </Button>
        <Button variant="primary" className="flex-1" busy={busy === 'approve'} disabled={!!busy} onClick={() => decide(true)}>
          {t.auth.approve}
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
// wherever the owner is asked to approve one: here, or on the server.
function AccessWarning({ app, onServer = false }: { app: AppRequest; onServer?: boolean }) {
  return (
    <>
      <div className="flex gap-3 rounded-2xl bg-sunken p-3.5 text-sm text-soft">
        <ShieldCheck className="mt-0.5 size-5 shrink-0 text-accent" />
        <p>{t.auth.access(onServer ? <Name>{app.name}</Name> : undefined)}</p>
      </div>
      <p className="mt-3 text-[13px] text-muted">
        {t.auth.goesTo(<b className="font-medium text-soft">{app.redirect}</b>, !!app.local, onServer)}
        {app.described_at && app.described_at !== app.redirect && <>{t.common.sentenceGap}{t.auth.describedAt(app.described_at)}</>}
        {t.common.sentenceGap}
        {t.auth.onlyIfYou}
      </p>
    </>
  )
}

function Name({ children }: { children: string }) {
  return <b className="font-semibold text-ink">{children}</b>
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
        <p className="mt-3 text-sm text-muted">{t.auth.nothingShared}</p>
      </>
    )
  }
  return (
    <>
      {viewer.setup && <p className="mb-3 text-sm text-soft">{t.auth.noPasskeyYet}</p>}
      <AccessWarning app={pending.data} onServer />
      <p className="mt-4 text-sm text-soft">{t.auth.runToApprove}</p>
      <pre className="mt-3 overflow-x-auto rounded-xl bg-sunken px-3.5 py-2.5 font-mono text-[13px]">atoll mcp approve {code}</pre>
      <p className="mt-3 text-[13px] text-muted">{redirect ? t.auth.approved : t.auth.waiting}</p>
    </>
  )
}
