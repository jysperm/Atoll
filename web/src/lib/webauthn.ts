import { ApiError, request } from './api'
import { t } from './i18n'

// Passkey ceremonies. The server speaks the WebAuthn JSON forms; these helpers
// convert to and from the binary forms the browser API takes, so the page
// does not depend on the newer parse/toJSON browser methods.

function decode(value: string): ArrayBuffer {
  const base64 = value.replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(base64 + '='.repeat((4 - (base64.length % 4)) % 4))
  const bytes = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
  return bytes.buffer
}

function encode(buffer: ArrayBuffer | null): string {
  if (!buffer) return ''
  let raw = ''
  for (const byte of new Uint8Array(buffer)) raw += String.fromCharCode(byte)
  return btoa(raw).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

type Json = Record<string, any>

function fail(err: unknown): never {
  if (err instanceof ApiError) throw err
  const name = (err as { name?: string })?.name
  if (name === 'NotAllowedError') throw new Error(t.errors.passkeyDismissed)
  if (name === 'InvalidStateError') throw new Error(t.errors.passkeyExists)
  if (name === 'SecurityError') throw new Error(t.errors.passkeyAddress)
  throw new Error(t.errors.passkeyFailed)
}

export function passkeysSupported(): boolean {
  return typeof window.PublicKeyCredential !== 'undefined' && !!navigator.credentials
}

interface Ceremony {
  options: { publicKey: Json }
  ceremony: string
}

export async function registerPasskey(params: { token?: string; name?: string; language?: string; label?: string }): Promise<void> {
  const query = new URLSearchParams()
  if (params.token) query.set('token', params.token)
  const begin = await request<Ceremony>('POST', '/api/auth/register/begin?' + query)
  const pk = begin.options.publicKey

  let credential: PublicKeyCredential
  try {
    credential = (await navigator.credentials.create({
      publicKey: {
        ...pk,
        challenge: decode(pk.challenge),
        user: { ...pk.user, id: decode(pk.user.id) },
        excludeCredentials: (pk.excludeCredentials ?? []).map((c: Json) => ({ ...c, id: decode(c.id) })),
      } as PublicKeyCredentialCreationOptions,
    })) as PublicKeyCredential
  } catch (err) {
    fail(err)
  }
  const response = credential.response as AuthenticatorAttestationResponse

  query.set('ceremony', begin.ceremony)
  if (params.name) query.set('name', params.name)
  if (params.language) query.set('language', params.language)
  if (params.label) query.set('label', params.label)
  await request('POST', '/api/auth/register/finish?' + query, {
    id: credential.id,
    rawId: encode(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment ?? undefined,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: {
      attestationObject: encode(response.attestationObject),
      clientDataJSON: encode(response.clientDataJSON),
      transports: response.getTransports?.() ?? [],
    },
  })
}

export async function signInWithPasskey(): Promise<void> {
  const begin = await request<Ceremony>('POST', '/api/auth/login/begin')
  const pk = begin.options.publicKey

  let credential: PublicKeyCredential
  try {
    credential = (await navigator.credentials.get({
      publicKey: {
        ...pk,
        challenge: decode(pk.challenge),
        allowCredentials: (pk.allowCredentials ?? []).map((c: Json) => ({ ...c, id: decode(c.id) })),
      } as PublicKeyCredentialRequestOptions,
    })) as PublicKeyCredential
  } catch (err) {
    fail(err)
  }
  const response = credential.response as AuthenticatorAssertionResponse

  await request('POST', '/api/auth/login/finish?ceremony=' + encodeURIComponent(begin.ceremony), {
    id: credential.id,
    rawId: encode(credential.rawId),
    type: credential.type,
    authenticatorAttachment: credential.authenticatorAttachment ?? undefined,
    clientExtensionResults: credential.getClientExtensionResults(),
    response: {
      authenticatorData: encode(response.authenticatorData),
      clientDataJSON: encode(response.clientDataJSON),
      signature: encode(response.signature),
      userHandle: encode(response.userHandle),
    },
  })
}
