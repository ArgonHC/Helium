// Notification settings: Web Push for when Helium is closed, desktop
// notifications and sounds while it is open, quiet hours, and the interface
// sound pack.

import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { setQuietHours } from '../../api/notifications'
import type { QuietHours } from '../../api/types'
import { audioEngine } from '../../audio/engine'
import type { SoundPack } from '../../audio/sounds'
import { Section, SelectField, Slider, Switch } from '../../components/form'
import { Alert, Button, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import {
  appPushState,
  disableAppPush,
  enableAppPush,
  inMobileShell,
  nativeNotifications,
  notificationPermission,
  requestNotificationPermission,
  shell,
  type AppPushState,
  type NotifyPermission,
} from '../../native'
import { disablePush, enablePush, pushSubscribed, pushSupport } from '../../pwa/push'
import { usePrefs } from '../../stores/prefs'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { initialDraft, minutesToTime, timeToMinutes, timeZones, weekdayNames } from '../notifications/quietHours'

/** Browser permission, known synchronously; the apps report theirs asynchronously. */
function browserPermission(): NotifyPermission | null {
  if (nativeNotifications) return null
  return typeof Notification === 'undefined' ? 'unsupported' : Notification.permission
}

export function NotificationsTab() {
  return (
    <>
      {inMobileShell ? <AppPushSection /> : shell === 'desktop' ? <DesktopAppSection /> : <PushSection />}
      <InAppSection />
      <QuietHoursSection />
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

/** Native push in the Android and iOS apps. */
function AppPushSection() {
  const { t } = useTranslation()
  const [state, setState] = useState<AppPushState | null>(null)
  const [busy, setBusy] = useState(false)

  const reload = useCallback(
    () =>
      appPushState().then(
        (s) => setState(s),
        () => setState(null),
      ),
    [],
  )

  useEffect(() => {
    let cancelled = false
    appPushState().then(
      (s) => {
        if (!cancelled) setState(s)
      },
      () => undefined,
    )
    return () => {
      cancelled = true
    }
  }, [])

  const toggle = async (on: boolean) => {
    setBusy(true)
    try {
      if (on) {
        if (!(await enableAppPush())) toast('settings.notifications.appPermissionDenied', 'warning')
      } else {
        await disableAppPush()
      }
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      await reload()
      setBusy(false)
    }
  }

  return (
    <Section
      title={t('settings.notifications.push')}
      description={t('settings.notifications.pushHint')}
      actions={state?.enabled ? <Tag tone="success">{t('settings.security.enabled')}</Tag> : undefined}
    >
      {state && !state.build && <Alert tone="info">{t('settings.notifications.appPushNoBuild')}</Alert>}
      {state?.build && !state.server && <Alert tone="info">{t('settings.notifications.appPushNoServer')}</Alert>}
      {state?.build && state.server && state.permission === 'denied' && <Alert tone="warning">{t('settings.notifications.appBlocked')}</Alert>}
      {state?.build && state.server && state.permission !== 'denied' && (
        <Switch
          label={t('settings.notifications.pushEnable')}
          description={t('settings.notifications.appPushDevice')}
          checked={state.enabled}
          disabled={busy}
          onChange={(v) => void toggle(v)}
        />
      )}
    </Section>
  )
}

/** The desktop app stays connected in the tray instead of using push. */
function DesktopAppSection() {
  const { t } = useTranslation()
  return (
    <Section title={t('settings.notifications.push')} description={t('settings.notifications.pushHint')}>
      <Alert tone="info">{t('settings.notifications.desktopAppPush')}</Alert>
    </Section>
  )
}

function InAppSection() {
  const { t } = useTranslation()
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const [permission, setPermission] = useState<NotifyPermission | null>(browserPermission)

  useEffect(() => {
    if (!nativeNotifications) return
    let cancelled = false
    notificationPermission().then(
      (p) => {
        if (!cancelled) setPermission(p)
      },
      () => undefined,
    )
    return () => {
      cancelled = true
    }
  }, [])

  const request = async () => {
    setPermission(await requestNotificationPermission())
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
          {t(nativeNotifications ? 'settings.notifications.appPermissionNeeded' : 'settings.notifications.permissionNeeded')}
          <Button variant="secondary" onClick={() => void request()}>
            {t('settings.notifications.allow')}
          </Button>
        </div>
      )}
      {synced.desktopNotifications && permission === 'denied' && (
        <Alert tone="warning">{t(nativeNotifications ? 'settings.notifications.appBlocked' : 'settings.notifications.blocked')}</Alert>
      )}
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

function QuietHoursSection() {
  const { t, i18n } = useTranslation()
  const saved = useRealtime((s) => s.quietHours)
  const base = useMemo(() => initialDraft(saved), [saved])
  const [draft, setDraft] = useState<QuietHours>(base)
  const [busy, setBusy] = useState(false)
  // Follow changes saved in another session.
  const [seen, setSeen] = useState(base)
  if (seen !== base) {
    setSeen(base)
    setDraft(base)
  }
  const zones = useMemo(() => timeZones(draft.timezone), [draft.timezone])
  const days = useMemo(() => weekdayNames(i18n.language), [i18n.language])
  const dirty = JSON.stringify(draft) !== JSON.stringify(base)
  const sameTime = draft.start === draft.end
  const noDays = draft.days === 0
  const update = (patch: Partial<QuietHours>) => setDraft((d) => ({ ...d, ...patch }))

  const save = async () => {
    if (busy || sameTime || noDays) return
    setBusy(true)
    try {
      const q = await setQuietHours(draft)
      useRealtime.getState().apply('notifications.updated', { quiet_hours: q })
      toast('settings.notifications.quietSaved', 'success')
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <Section title={t('settings.notifications.quiet')} description={t('settings.notifications.quietHint')}>
      <Switch label={t('settings.notifications.quietEnable')} checked={draft.enabled} onChange={(v) => update({ enabled: v })} />
      <div className="grid gap-4 sm:grid-cols-3">
        <TextField
          label={t('settings.notifications.quietStart')}
          type="time"
          required
          value={minutesToTime(draft.start)}
          onChange={(e) => {
            const v = timeToMinutes(e.target.value)
            if (v !== null) update({ start: v })
          }}
        />
        <TextField
          label={t('settings.notifications.quietEnd')}
          type="time"
          required
          value={minutesToTime(draft.end)}
          error={sameTime ? t('settings.notifications.quietSameTime') : null}
          onChange={(e) => {
            const v = timeToMinutes(e.target.value)
            if (v !== null) update({ end: v })
          }}
        />
        <SelectField
          label={t('settings.notifications.quietTimezone')}
          value={draft.timezone}
          onChange={(e) => update({ timezone: e.target.value })}
          options={zones.map((z) => ({ value: z, label: z.replaceAll('_', ' ') }))}
        />
      </div>
      <fieldset>
        <legend className="mb-1.5 text-xs font-semibold tracking-wide text-muted uppercase">{t('settings.notifications.quietDays')}</legend>
        <div className="flex flex-wrap gap-1.5">
          {days.map((name, i) => {
            const on = (draft.days & (1 << i)) !== 0
            return (
              <button
                key={i}
                type="button"
                aria-pressed={on}
                onClick={() => update({ days: draft.days ^ (1 << i) })}
                className={`min-w-11 rounded-md border px-2.5 py-1.5 text-sm ${on ? 'border-accent bg-accent/15 text-text' : 'border-border text-muted hover:bg-surface-2'}`}
              >
                {name}
              </button>
            )
          })}
        </div>
        <p className={`mt-1.5 text-xs ${noDays ? 'text-danger' : 'text-muted'}`}>
          {noDays ? t('settings.notifications.quietNoDays') : t('settings.notifications.quietDaysHint')}
        </p>
      </fieldset>
      <div className="flex justify-end gap-2">
        {dirty && (
          <Button variant="ghost" onClick={() => setDraft(base)}>
            {t('app.cancel')}
          </Button>
        )}
        <Button disabled={!dirty || sameTime || noDays} onClick={() => void save()}>
          {t('ui.save')}
        </Button>
      </div>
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
