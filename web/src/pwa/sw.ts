/// <reference lib="webworker" />
// Service worker: precaches the app shell (Workbox), serves the SPA offline
// and shows Web Push notifications.

import { clientsClaim } from 'workbox-core'
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute } from 'workbox-precaching'
import { NavigationRoute, registerRoute } from 'workbox-routing'

declare const self: ServiceWorkerGlobalScope & { __WB_MANIFEST: (string | { url: string; revision: string | null })[] }

interface PushPayload {
  title?: string
  body?: string
  url?: string
  tag?: string
  kind?: 'dm' | 'mention' | 'message' | 'missed_call' | 'event'
}

cleanupOutdatedCaches()
precacheAndRoute(self.__WB_MANIFEST)

// SPA navigations fall back to the cached index.html; the API, the
// WebSocket and file downloads always go to the network.
registerRoute(
  new NavigationRoute(createHandlerBoundToURL('/index.html'), {
    denylist: [/^\/api\//, /^\/ws/],
  }),
)

// A new version waits until the page asks it to take over (update prompt).
self.addEventListener('message', (event: ExtendableMessageEvent) => {
  if ((event.data as { type?: string } | null)?.type === 'SKIP_WAITING') void self.skipWaiting()
})
clientsClaim()

/** Only same-origin, relative app paths are opened from notifications. */
function safePath(url: string | undefined): string {
  if (!url) return '/'
  try {
    const parsed = new URL(url, self.location.origin)
    if (parsed.origin !== self.location.origin) return '/'
    return parsed.pathname + parsed.search + parsed.hash
  } catch {
    return '/'
  }
}

self.addEventListener('push', (event: PushEvent) => {
  let data: PushPayload
  try {
    data = (event.data?.json() ?? {}) as PushPayload
  } catch {
    data = { body: event.data?.text() ?? '' }
  }
  const title = (data.title ?? 'Helium').slice(0, 120)
  const options: NotificationOptions & { renotify?: boolean } = {
    body: (data.body ?? '').slice(0, 500),
    tag: data.tag,
    renotify: !!data.tag,
    icon: '/icons/icon-192.png',
    badge: '/icons/badge-96.png',
    data: { url: safePath(data.url), kind: data.kind },
    requireInteraction: data.kind === 'missed_call' ? false : undefined,
  }
  event.waitUntil(self.registration.showNotification(title, options))
})

self.addEventListener('notificationclick', (event: NotificationEvent) => {
  event.notification.close()
  const path = safePath((event.notification.data as { url?: string } | null)?.url)
  event.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
      for (const client of windows) {
        if (new URL(client.url).origin === self.location.origin) {
          await client.focus()
          if ('navigate' in client) await (client as WindowClient).navigate(path).catch(() => undefined)
          return
        }
      }
      await self.clients.openWindow(path)
    })(),
  )
})

// The browser rotated the push subscription: tell open pages to re-register.
self.addEventListener('pushsubscriptionchange', (event: Event) => {
  const ev = event as ExtendableEvent
  ev.waitUntil(
    (async () => {
      const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
      for (const client of windows) client.postMessage({ type: 'PUSH_SUBSCRIPTION_CHANGED' })
    })(),
  )
})
