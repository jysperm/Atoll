import { useQuery } from '@tanstack/react-query'
import { request } from './api'

// Notifications on this device. What is pushed, and to which devices, is up to
// the instance; the service worker shows it.

export type PushChoice = 'off' | 'following' | 'everyone'

export interface PushSettings {
  public_key: string
  filter: Record<string, PushChoice>
}

// Where iPhones and iPads stand apart: they take notifications only from a
// website on the home screen, opened from there.
const isApple = /iPhone|iPad/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)

export type PushSupport = 'yes' | 'home-screen' | 'no'

export function pushSupport(): PushSupport {
  if ('serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window) return 'yes'
  return isApple && !window.matchMedia('(display-mode: standalone)').matches ? 'home-screen' : 'no'
}

// The worker controls no pages, not even Atoll's: the domain may also host
// another website, with a worker of its own.
const workerPath = '/assets/sw.js'
const workerScope = '/assets/'

// Without a worker of Atoll's, the browser answers with the other website's.
async function registration(): Promise<ServiceWorkerRegistration | undefined> {
  const found = await navigator.serviceWorker.getRegistration(workerScope)
  return found && new URL(found.scope).pathname === workerScope ? found : undefined
}

async function register(): Promise<ServiceWorkerRegistration> {
  const added = await navigator.serviceWorker.register(workerPath)
  const starting = added.installing ?? added.waiting
  if (!added.active && starting) {
    await new Promise<void>((done) => starting.addEventListener('statechange', () => starting.state === 'activated' && done()))
  }
  return added
}

async function current(): Promise<PushSubscription | null> {
  if (pushSupport() !== 'yes') return null
  return (await (await registration())?.pushManager.getSubscription()) ?? null
}

function decode(key: string): Uint8Array<ArrayBuffer> {
  return Uint8Array.from(atob(key.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0))
}

function encode(key: ArrayBuffer | null | undefined): string {
  return btoa(String.fromCharCode(...new Uint8Array(key ?? new ArrayBuffer()))).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

async function subscribe(on: ServiceWorkerRegistration, key: string): Promise<void> {
  const subscription = await on.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: decode(key) })
  await request('POST', '/api/push/subscriptions', subscription.toJSON())
}

// keepPush tells the instance about this device again, and returns whether
// notifications are on here. The instance forgets a device when its session
// ends, and an instance set up anew has another key.
export async function keepPush(): Promise<boolean> {
  const subscription = await current()
  if (!subscription || Notification.permission !== 'granted') return false
  const worker = (await registration())!
  // The browser would look for a newer worker by itself only if it controlled pages.
  worker.update().catch(() => {})
  const { public_key } = await request<PushSettings>('GET', '/api/push')
  if (encode(subscription.options.applicationServerKey) === public_key) {
    await request('POST', '/api/push/subscriptions', subscription.toJSON())
  } else {
    await subscription.unsubscribe()
    await subscribe(worker, public_key)
  }
  return true
}

// Whether notifications are on here, found out once for every opening of the interface.
export function usePushHere(owner = true) {
  return useQuery({ queryKey: ['push', 'here'], queryFn: keepPush, enabled: owner, staleTime: Infinity, gcTime: Infinity, refetchOnReconnect: false })
}

// Changes nothing when the owner, or the browser for them, declines.
export async function turnOnPush(key: string): Promise<void> {
  // Asked for first: Safari wants it to follow the click at once.
  if ((await Notification.requestPermission()) !== 'granted') return
  await subscribe(await register(), key)
}

export async function turnOffPush(): Promise<void> {
  const subscription = await current()
  if (!subscription) return
  const { id } = await request<{ id: string }>('POST', '/api/push/subscriptions', subscription.toJSON())
  await request('DELETE', '/api/push/subscriptions/' + id)
  await subscription.unsubscribe()
}

// For signing out, with which the instance forgets this device by itself.
export async function forgetPush(): Promise<void> {
  await (await current())?.unsubscribe()
  await closeShown()
  showBadge(0)
}

export async function closeShown(): Promise<void> {
  if (pushSupport() !== 'yes') return
  const shown = (await (await registration())?.getNotifications()) ?? []
  shown.forEach((notification) => notification.close())
}

// What the service worker tells open pages: that a notification has come, or
// was clicked while they show the list.
export type WorkerMessage = 'pushed' | 'clicked'

export function onWorker(message: WorkerMessage, then: () => void): () => void {
  if (!('serviceWorker' in navigator)) return () => {}
  const listener = (event: MessageEvent) => void (event.data === message && then())
  navigator.serviceWorker.addEventListener('message', listener)
  return () => navigator.serviceWorker.removeEventListener('message', listener)
}

// The number on the icon of the installed app.
export function showBadge(unread: number): void {
  const done = unread ? navigator.setAppBadge?.(unread) : navigator.clearAppBadge?.()
  done?.catch(() => {})
}
