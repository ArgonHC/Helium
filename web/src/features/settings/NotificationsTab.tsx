// Notification settings: Web Push for when Helium is closed, desktop
// notifications and sounds while it is open, and the interface sound pack.

import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { audioEngine } from '../../audio/engine'
import type { SoundPack } from '../../audio/sounds'
import { Section, SelectField, Slider, Switch } from '../../components/form'
import { Alert, Button, Tag } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { disablePush, enablePush, pushSubscribed, pushSupport } from '../../pwa/push'
import { usePrefs } from '../../stores/prefs'
import { toast } from '../../stores/toasts'

type PermissionState = NotificationPermission | 'unsupported'

function notificationPermission(): PermissionState {
  return typeof Notification === 'undefined' ? 'unsupported' : Notification.permission
}

export function NotificationsTab() {
  return (
    <>
      <PushSection />
      <InAppSection />
      <SoundsSection />
    </>
  )
}

function PushSection() {
  const { t } = useTranslation()
  const [support, setSupport] = useState(pushSupport)
  const [subscribed, setSubscribed] = useState<boolean | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    let cancelled = false
    pushSubscribed()
      .then((v) => {
        if (!cancelled) setSubscribed(v)
      })
      .catch(() => {
        if (!cancelled) setSubscribed(false)
      })
    return () => {
      cancelled = true
    }
  }, [])

  const toggle = async (on: boolean) => {
    setBusy(true)
    try {
      if (on) {
        const ok = await enablePush()
        setSubscribed(ok)
        if (!ok) toast('settings.notifications.permissionDenied', 'warning')
      } else {
        await disablePush()
        setSubscribed(false)
      }
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setSupport(pushSupport())
      setBusy(false)
    }
  }

  return (
    <Section
      title={t('settings.notifications.push')}
      description={t('settings.notifications.pushHint')}
      actions={subscribed ? <Tag tone="success">{t('settings.security.enabled')}</Tag> : undefined}
    >
      {support === 'unsupported' && <Alert tone="info">{t('settings.notifications.pushUnsupported')}</Alert>}
      {support === 'denied' && <Alert tone="warning">{t('settings.notifications.blocked')}</Alert>}
      {support === 'supported' && (
        <Switch
          label={t('settings.notifications.pushEnable')}
          description={t('settings.notifications.pushDevice')}
          checked={subscribed === true}
          disabled={busy || subscribed === null}
          onChange={(v) => void toggle(v)}
        />
      )}
    </Section>
  )
}

function InAppSection() {
  const { t } = useTranslation()
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const [permission, setPermission] = useState<PermissionState>(notificationPermission)

  const request = async () => {
    if (typeof Notification === 'undefined') return
    setPermission(await Notification.requestPermission())
  }

  return (
    <Section title={t('settings.notifications.inApp')} description={t('settings.notifications.inAppHint')}>
      <Switch
        label={t('settings.notifications.desktop')}
        description={t('settings.notifications.desktopHint')}
        checked={synced.desktopNotifications}
        disabled={permission === 'unsupported'}
        onChange={(v) => {
          update({ desktopNotifications: v })
          if (v && permission === 'default') void request()
        }}
      />
      {synced.desktopNotifications && permission === 'default' && (
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted">
          {t('settings.notifications.permissionNeeded')}
          <Button variant="secondary" onClick={() => void request()}>
            {t('settings.notifications.allow')}
          </Button>
        </div>
      )}
      {synced.desktopNotifications && permission === 'denied' && <Alert tone="warning">{t('settings.notifications.blocked')}</Alert>}
      <Switch
        label={t('settings.notifications.messageSounds')}
        description={t('settings.notifications.messageSoundsHint')}
        checked={synced.messageSounds}
        onChange={(v) => update({ messageSounds: v })}
      />
      <p className="text-xs text-muted">{t('settings.notifications.dndHint')}</p>
    </Section>
  )
}

function SoundsSection() {
  const { t } = useTranslation()
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const packs: { value: SoundPack; label: string }[] = [
    { value: 'classic', label: t('settings.notifications.packs.classic') },
    { value: 'soft', label: t('settings.notifications.packs.soft') },
    { value: 'off', label: t('settings.notifications.packs.off') },
  ]
  const test = () => {
    audioEngine
      .ensureContext()
      .then(() => audioEngine.sounds.play('mention'))
      .catch(() => undefined)
  }
  return (
    <Section title={t('settings.notifications.sounds')} description={t('settings.notifications.soundsHint')}>
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          label={t('settings.notifications.soundPack')}
          value={synced.soundPack}
          onChange={(e) => update({ soundPack: e.target.value as SoundPack })}
          options={packs}
        />
        <Slider
          label={t('settings.notifications.soundVolume')}
          min={0}
          max={100}
          step={5}
          value={synced.soundVolume}
          display={`${synced.soundVolume} %`}
          disabled={synced.soundPack === 'off'}
          onChange={(v) => update({ soundVolume: v })}
        />
      </div>
      <div>
        <Button variant="secondary" disabled={synced.soundPack === 'off' || synced.soundVolume === 0} onClick={test}>
          {t('settings.notifications.testSound')}
        </Button>
      </div>
    </Section>
  )
}
