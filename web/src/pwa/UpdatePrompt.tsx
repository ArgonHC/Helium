import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { useRegisterSW } from 'virtual:pwa-register/react'
import { Button } from '../components/ui'
import { syncPushSubscription } from './push'

const CHECK_INTERVAL_MS = 30 * 60_000

/** Registers the service worker and offers a reload when a new build is ready. */
export function UpdatePrompt() {
  const { t } = useTranslation()
  const {
    needRefresh: [needRefresh, setNeedRefresh],
    updateServiceWorker,
  } = useRegisterSW({
    onRegisteredSW(_url, registration) {
      if (!registration) return
      setInterval(() => {
        if (navigator.onLine) void registration.update()
      }, CHECK_INTERVAL_MS)
    },
    onRegisterError(err) {
      console.warn('service worker registration failed', err)
    },
  })

  useEffect(() => {
    if (!('serviceWorker' in navigator)) return
    const onMessage = (ev: MessageEvent) => {
      if ((ev.data as { type?: string } | null)?.type === 'PUSH_SUBSCRIPTION_CHANGED') {
        syncPushSubscription().catch((err: unknown) => console.warn('push re-subscription failed', err))
      }
    }
    navigator.serviceWorker.addEventListener('message', onMessage)
    return () => navigator.serviceWorker.removeEventListener('message', onMessage)
  }, [])

  if (!needRefresh) return null
  return (
    <div role="status" className="fixed bottom-[calc(1rem+env(safe-area-inset-bottom))] left-[calc(1rem+env(safe-area-inset-left))] z-50 flex max-w-sm items-center gap-3 rounded-lg border border-border bg-surface-2 px-4 py-3 text-sm shadow-lg">
      <p className="flex-1">{t('pwa.updateReady')}</p>
      <Button className="px-3 py-1 text-xs" onClick={() => void updateServiceWorker(true)}>
        {t('pwa.reload')}
      </Button>
      <Button variant="ghost" className="px-2 py-1 text-xs" onClick={() => setNeedRefresh(false)}>
        {t('app.dismiss')}
      </Button>
    </div>
  )
}
