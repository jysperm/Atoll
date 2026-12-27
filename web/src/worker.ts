import type { Sentences } from './locales/notifications'
import { sentences } from './locales/notifications'
import type { Language } from './lib/languages'

// The service worker shows what the instance pushes while no page is open. It
// does nothing else: the interface always comes from the instance.

declare const self: ServiceWorkerGlobalScope

// What is used here of the message in API.md, under "Push".
interface PushMessage {
  id: number
  kind: string
  language: string
  actor: { domain: string; name?: string }
  emoji?: string
  group?: { name?: string }
  moved_to?: string
  excerpt?: string
  unread: number
}

interface Shown {
  title: string
  body?: string
}

function describe(m: PushMessage, words: Sentences): Shown {
  const who = m.actor.name?.trim() || m.actor.domain
  const group = m.group?.name || words.aGroup
  const fill = (sentence: string) => sentence.replace('{who}', () => who).replace('{group}', () => group).replace('{domain}', () => m.moved_to ?? '')
  switch (m.kind) {
    case 'reply':
      return { title: fill(words.replied), body: m.excerpt }
    case 'mention':
      return { title: fill(words.mentioned), body: m.excerpt }
    case 'quote':
      return { title: fill(words.quoted), body: m.excerpt }
    case 'reaction':
      return { title: `${fill(words.reacted)} ${m.emoji ?? ''}`.trim(), body: m.excerpt }
    case 'follow':
      return { title: fill(words.followed) }
    // These two are too long for a title, which phones cut off.
    case 'moved':
      return { title: who, body: fill(words.moved) }
    case 'outside_mention':
      return { title: who, body: fill(words.linked) }
    case 'invite':
      return { title: fill(words.invited) }
    case 'join_request':
      return { title: fill(words.askedToJoin) }
    case 'member_joined':
      return { title: fill(words.joined) }
    case 'member_left':
      return { title: fill(words.left) }
    case 'group_joined':
      return { title: fill(words.youJoined) }
    default:
      return { title: words.other }
  }
}

// Told of what happens as in WorkerMessage of lib/push.ts.
const windows = () => self.clients.matchAll({ type: 'window', includeUncontrolled: true })

async function show(event: PushEvent) {
  let message: PushMessage | undefined
  try {
    message = event.data?.json()
  } catch {
    // Something has to be shown for every push, or the browser takes the permission away.
  }
  const words = (message && sentences[message.language as Language]) ?? sentences.en
  const { title, body }: Shown = message ? describe(message, words) : { title: words.other }
  if (message) await self.navigator.setAppBadge?.(message.unread).catch(() => {})
  await self.registration.showNotification(title, {
    body,
    icon: '/icon-192.png',
    lang: message?.language,
    // The same notification again, such as for further reactions, takes the place of the earlier one.
    tag: message && String(message.id),
  })
  for (const client of await windows()) client.postMessage('pushed')
  // When this ends, Chrome looks for what was shown, and adds a notification of
  // its own if there is nothing. macOS can take most of a second to list ours.
  await new Promise((done) => setTimeout(done, 2000))
}

// Always the list, which has the other new ones too, and marks them all as read.
async function openList() {
  const url = new URL('/notifications', self.location.origin).href
  // Other pages stay as they are: something may be half written there.
  const there = (await windows()).find((client) => client.url === url)
  if (!there) return void (await self.clients.openWindow(url))
  there.postMessage('clicked')
  await there.focus()
}

// The browser gave this device another address, which the instance has to know.
async function renew(event: PushSubscriptionChangeEvent) {
  const subscription = event.newSubscription ?? (await self.registration.pushManager.subscribe(event.oldSubscription?.options))
  await fetch('/api/push/subscriptions', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(subscription),
  })
}

self.addEventListener('install', () => void self.skipWaiting())
self.addEventListener('push', (event) => event.waitUntil(show(event)))
self.addEventListener('pushsubscriptionchange', (event) => event.waitUntil(renew(event)))
self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  event.waitUntil(openList())
})
