// Audio and video settings: devices, microphone test, voice activation or
// push-to-talk, processing, volumes, global hotkeys (desktop app or the
// companion) and the camera.

import { useEffect, useState, useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import type { CompanionStatus } from '../../audio/companion'
import { DEFAULT_DEVICE, deviceConstraint, mediaErrorKey, outputSelectionSupported, type DeviceInfo } from '../../audio/devices'
import { audioEngine, type NoiseSuppression } from '../../audio/engine'
import { bindingLabel, parseBinding, serializeBinding, type PttBinding } from '../../audio/ptt'
import { LevelMeter } from '../../components/LevelMeter'
import { Section, SelectField, Slider, Switch } from '../../components/form'
import { Alert, Button, Kbd, Tag, TextField } from '../../components/ui'
import { VideoView } from '../../components/VideoView'
import { SoundboardVolumeSlider } from '../apps/soundboard/Soundboard'
import { hotkeyStatus, inMobileShell, requestHotkeyPermission, shell, type HotkeyStatus, type SystemHotkeys } from '../../native'
import { usePrefs, type InputMode } from '../../stores/prefs'
import { toast } from '../../stores/toasts'
import { companion, startMicTest, stopMicTest, useVoice } from '../../stores/voice'
import { useDevices } from './useDevices'

function deviceOptions(list: DeviceInfo[], fallbackLabel: (index: number) => string, defaultLabel: string, selected: string) {
  const options = [{ value: DEFAULT_DEVICE, label: defaultLabel }]
  list.forEach((d, i) => {
    if (d.deviceId === DEFAULT_DEVICE) return
    options.push({ value: d.deviceId, label: d.label || fallbackLabel(i + 1) })
  })
  // Keep a remembered device selectable while it is unplugged.
  if (!options.some((o) => o.value === selected)) options.push({ value: selected, label: fallbackLabel(0) })
  return options
}

// ---------------------------------------------------------------------------
// Audio
// ---------------------------------------------------------------------------

export function AudioTab() {
  return (
    <>
      <DevicesSection />
      <MicTestSection />
      <InputModeSection />
      <ProcessingSection />
      {shell === 'desktop' ? <DesktopHotkeysSection /> : !inMobileShell && <CompanionSection />}
    </>
  )
}

function DevicesSection() {
  const { t } = useTranslation()
  const { devices, requestLabels } = useDevices()
  const device = usePrefs((s) => s.device)
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const updateDevice = usePrefs((s) => s.updateDevice)
  const canPickOutput = outputSelectionSupported()
  return (
    <Section title={t('settings.audio.devices')}>
      {!devices.labelled && (
        <Alert tone="info">
          <span className="flex flex-wrap items-center gap-2">
            {t('settings.audio.labelsHint')}
            <Button variant="secondary" onClick={() => void requestLabels('audio')}>
              {t('settings.audio.allowAccess')}
            </Button>
          </span>
        </Alert>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <SelectField
          label={t('settings.audio.input')}
          value={device.inputDeviceId}
          onChange={(e) => updateDevice({ inputDeviceId: e.target.value })}
          options={deviceOptions(devices.inputs, (i) => t('settings.audio.microphoneN', { n: i }), t('settings.audio.systemDefault'), device.inputDeviceId)}
        />
        <SelectField
          label={t('settings.audio.output')}
          value={device.outputDeviceId}
          disabled={!canPickOutput}
          hint={canPickOutput ? undefined : t('settings.audio.outputUnsupported')}
          onChange={(e) => updateDevice({ outputDeviceId: e.target.value })}
          options={deviceOptions(devices.outputs, (i) => t('settings.audio.speakerN', { n: i }), t('settings.audio.systemDefault'), device.outputDeviceId)}
        />
        <Slider
          label={t('settings.audio.inputGain')}
          min={0}
          max={200}
          step={5}
          value={synced.inputGain}
          display={`${synced.inputGain} %`}
          onChange={(v) => update({ inputGain: v })}
        />
        <Slider
          label={t('settings.audio.outputVolume')}
          min={0}
          max={200}
          step={5}
          value={synced.outputVolume}
          display={`${synced.outputVolume} %`}
          onChange={(v) => update({ outputVolume: v })}
        />
        <SoundboardVolumeSlider />
      </div>
    </Section>
  )
}

function MicTestSection() {
  const { t } = useTranslation()
  const [testing, setTesting] = useState(false)
  const [loopback, setLoopback] = useState(false)
  const [starting, setStarting] = useState(false)
  const inVoice = useVoice((s) => s.channelId !== null)
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const vad = synced.inputMode === 'vad'

  // Leaving the tab or closing the settings ends the test.
  useEffect(() => () => stopMicTest(), [])

  const start = async () => {
    setStarting(true)
    try {
      await startMicTest()
      setTesting(true)
    } catch (err) {
      stopMicTest()
      toast(mediaErrorKey(err), 'error')
    } finally {
      setStarting(false)
    }
  }

  const stop = () => {
    stopMicTest()
    setTesting(false)
    setLoopback(false)
  }

  const toggleLoopback = (on: boolean) => {
    audioEngine.setLoopback(on)
    setLoopback(on)
  }

  const active = testing || inVoice
  return (
    <Section
      title={t('settings.audio.test')}
      description={t('settings.audio.testHint')}
      actions={
        testing ? (
          <Button variant="secondary" onClick={stop}>
            {t('settings.audio.stopTest')}
          </Button>
        ) : (
          <Button variant="secondary" busy={starting} disabled={inVoice} onClick={() => void start()}>
            {t('settings.audio.startTest')}
          </Button>
        )
      }
    >
      {inVoice && !testing && <p className="text-sm text-muted">{t('settings.audio.testInVoice')}</p>}
      {active && (
        <div className="flex flex-col gap-2">
          <LevelMeter thresholdDb={vad ? synced.vadThresholdDb : undefined} onThresholdChange={vad ? (db) => update({ vadThresholdDb: db }) : undefined} />
          <p className="text-xs text-muted">{vad ? t('settings.audio.meterVadHint') : t('settings.audio.meterPttHint')}</p>
        </div>
      )}
      {testing && <Switch label={t('settings.audio.loopback')} description={t('settings.audio.loopbackHint')} checked={loopback} onChange={toggleLoopback} />}
    </Section>
  )
}

function InputModeSection() {
  const { t } = useTranslation()
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const forced = useVoice((s) => s.join?.force_push_to_talk ?? false)
  const [hotkeys] = useHotkeyStatus()
  const pttHint = hotkeys?.system ? 'pttKeyHintSystem' : shell === 'desktop' ? 'pttKeyHintDesktop' : inMobileShell ? 'pttKeyHintApp' : 'pttKeyHint'
  const modes: { id: InputMode; label: string; hint: string }[] = [
    { id: 'vad', label: t('settings.audio.vad'), hint: t('settings.audio.vadHint') },
    { id: 'ptt', label: t('settings.audio.ptt'), hint: t('settings.audio.pttHint') },
  ]
  return (
    <Section title={t('settings.audio.inputMode')}>
      {forced && <Alert tone="info">{t('settings.audio.pttForced')}</Alert>}
      <fieldset className="grid gap-2 sm:grid-cols-2">
        <legend className="sr-only">{t('settings.audio.inputMode')}</legend>
        {modes.map((m) => (
          <label
            key={m.id}
            className={`flex cursor-pointer items-start gap-3 rounded-md border p-3 ${synced.inputMode === m.id ? 'border-accent bg-accent/10' : 'border-border hover:bg-surface-2'}`}
          >
            <input
              type="radio"
              name="input-mode"
              value={m.id}
              checked={synced.inputMode === m.id}
              onChange={() => update({ inputMode: m.id })}
              className="mt-1 accent-accent"
            />
            <span>
              <span className="block text-sm font-medium">{m.label}</span>
              <span className="block text-xs text-muted">{m.hint}</span>
            </span>
          </label>
        ))}
      </fieldset>
      {synced.inputMode === 'vad' ? (
        <div className="grid gap-4 sm:grid-cols-2">
          <Slider
            label={t('settings.audio.threshold')}
            min={-90}
            max={-10}
            value={synced.vadThresholdDb}
            display={`${synced.vadThresholdDb} dB`}
            hint={t('settings.audio.thresholdHint')}
            onChange={(v) => update({ vadThresholdDb: v })}
          />
          <Slider
            label={t('settings.audio.hold')}
            min={50}
            max={2000}
            step={50}
            value={synced.vadHoldMs}
            display={`${synced.vadHoldMs} ms`}
            hint={t('settings.audio.holdHint')}
            onChange={(v) => update({ vadHoldMs: v })}
          />
        </div>
      ) : null}
      {(synced.inputMode === 'ptt' || forced) && (
        <div className="grid gap-4 sm:grid-cols-2">
          <KeyPicker
            label={t('settings.audio.pttKey')}
            hint={t(`settings.audio.${pttHint}`)}
            value={synced.pttKey}
            onChange={(key) => update({ pttKey: key })}
          />
          <Slider
            label={t('settings.audio.release')}
            min={0}
            max={2000}
            step={50}
            value={synced.pttReleaseMs}
            display={`${synced.pttReleaseMs} ms`}
            hint={t('settings.audio.releaseHint')}
            onChange={(v) => update({ pttReleaseMs: v })}
          />
        </div>
      )}
    </Section>
  )
}

interface KeyPickerProps {
  label: string
  hint: string
  value: string | null
  onChange: (key: string | null) => void
}

/** Binds a key or a middle/side mouse button (serialized PttBinding). */
function KeyPicker({ label, hint, value, onChange }: KeyPickerProps) {
  const { t } = useTranslation()
  const [listening, setListening] = useState(false)
  const binding = parseBinding(value)

  useEffect(() => {
    if (!listening) return
    const finish = (b: PttBinding | null) => {
      if (b) onChange(serializeBinding(b))
      setListening(false)
    }
    const onKey = (e: KeyboardEvent) => {
      e.preventDefault()
      e.stopPropagation()
      if (e.code === 'Escape') finish(null)
      else if (e.code) finish({ type: 'key', code: e.code })
    }
    // Left and right click stay usable; middle and side buttons can be bound.
    const onMouse = (e: MouseEvent) => {
      if (e.button === 0 || e.button === 2) return
      e.preventDefault()
      e.stopPropagation()
      finish({ type: 'mouse', button: e.button })
    }
    window.addEventListener('keydown', onKey, true)
    window.addEventListener('mousedown', onMouse, true)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      window.removeEventListener('mousedown', onMouse, true)
    }
  }, [listening, onChange])

  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-xs font-semibold tracking-wide text-muted uppercase">{label}</span>
      <div className="flex flex-wrap items-center gap-2">
        <Kbd>{binding ? bindingLabel(binding) : t('settings.audio.noKey')}</Kbd>
        <Button variant={listening ? 'primary' : 'secondary'} onClick={() => setListening((v) => !v)} aria-pressed={listening}>
          {listening ? t('settings.audio.pressKey') : t('settings.audio.changeKey')}
        </Button>
        {binding && !listening && (
          <Button variant="ghost" onClick={() => onChange(null)}>
            {t('settings.audio.clearKey')}
          </Button>
        )}
      </div>
      <p className="text-xs text-muted">{hint}</p>
    </div>
  )
}

function ProcessingSection() {
  const { t } = useTranslation()
  const synced = usePrefs((s) => s.synced)
  const update = usePrefs((s) => s.update)
  const options: { value: NoiseSuppression; label: string }[] = [
    { value: 'rnnoise', label: t('settings.audio.noise.rnnoise') },
    { value: 'browser', label: t('settings.audio.noise.browser') },
    { value: 'off', label: t('settings.audio.noise.off') },
  ]
  return (
    <Section title={t('settings.audio.processing')}>
      <SelectField
        label={t('settings.audio.noiseSuppression')}
        value={synced.noiseSuppression}
        hint={t('settings.audio.noiseHint')}
        onChange={(e) => update({ noiseSuppression: e.target.value as NoiseSuppression })}
        options={options}
        className="max-w-sm"
      />
      <Switch
        label={t('settings.audio.echoCancellation')}
        description={t('settings.audio.echoHint')}
        checked={synced.echoCancellation}
        onChange={(v) => update({ echoCancellation: v })}
      />
      <Switch
        label={t('settings.audio.autoGain')}
        description={t('settings.audio.autoGainHint')}
        checked={synced.autoGainControl}
        onChange={(v) => update({ autoGainControl: v })}
      />
    </Section>
  )
}

/** Hotkey support of the desktop app, null elsewhere and until it is known. */
function useHotkeyStatus(): [HotkeyStatus | null, (status: HotkeyStatus | null) => void] {
  const [status, setStatus] = useState<HotkeyStatus | null>(null)
  useEffect(() => {
    if (shell !== 'desktop') return
    let cancelled = false
    const refresh = () =>
      hotkeyStatus().then(
        (s) => {
          if (!cancelled) setStatus(s)
        },
        () => undefined,
      )
    void refresh()
    // The keys may have been changed in the system's settings (Linux).
    window.addEventListener('focus', refresh)
    return () => {
      cancelled = true
      window.removeEventListener('focus', refresh)
    }
  }, [])
  return [status, setStatus]
}

/** Global hotkeys of the desktop app: read while other programs are focused. */
function DesktopHotkeysSection() {
  const { t } = useTranslation()
  const device = usePrefs((s) => s.device)
  const updateDevice = usePrefs((s) => s.updateDevice)
  const [status, setStatus] = useHotkeyStatus()
  const [asked, setAsked] = useState(false)

  const askPermission = async () => {
    setAsked(true)
    try {
      setStatus(await requestHotkeyPermission())
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: err instanceof Error ? err.message : String(err) })
    }
  }

  if (status?.system) return <SystemHotkeysSection system={status.system} onChoose={askPermission} />
  return (
    <Section title={t('settings.audio.companion')} description={t('settings.audio.hotkeysHint')}>
      {status && !status.supported && <Alert tone="warning">{t('settings.audio.hotkeysUnsupported')}</Alert>}
      {status?.supported && !status.permitted && (
        <Alert tone="warning">
          <span className="flex flex-wrap items-center gap-2">
            {t(asked ? 'settings.audio.hotkeysPermissionAsked' : 'settings.audio.hotkeysPermission')}
            {!asked && (
              <Button variant="secondary" onClick={() => void askPermission()}>
                {t('settings.notifications.allow')}
              </Button>
            )}
          </span>
        </Alert>
      )}
      <div className="grid gap-4 sm:grid-cols-2">
        <KeyPicker
          label={t('settings.audio.hotkeyMute')}
          hint={t('settings.audio.hotkeyMuteHint')}
          value={device.hotkeyMute || null}
          onChange={(key) => updateDevice({ hotkeyMute: key ?? '' })}
        />
        <KeyPicker
          label={t('settings.audio.hotkeyDeafen')}
          hint={t('settings.audio.hotkeyDeafenHint')}
          value={device.hotkeyDeafen || null}
          onChange={(key) => updateDevice({ hotkeyDeafen: key ?? '' })}
        />
      </div>
    </Section>
  )
}

/** Linux: the keys are chosen in a dialog or the settings of the system. */
function SystemHotkeysSection({ system, onChoose }: { system: SystemHotkeys; onChoose: () => Promise<void> }) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  const rows = [
    { key: system.keys.ptt, label: t('settings.audio.pttKey') },
    { key: system.keys.mute, label: t('settings.audio.hotkeyMute') },
    { key: system.keys.deafen, label: t('settings.audio.hotkeyDeafen') },
  ]
  const canOpen = !system.confirmed || system.configurable
  const choose = () => {
    setBusy(true)
    void onChoose().finally(() => setBusy(false))
  }
  return (
    <Section title={t('settings.audio.companion')} description={t('settings.audio.systemKeysHint')}>
      <dl className="grid gap-4 sm:grid-cols-3">
        {rows.map((r) => (
          <div key={r.label} className="flex flex-col items-start gap-1.5">
            <dt className="text-xs font-semibold tracking-wide text-muted uppercase">{r.label}</dt>
            <dd>
              <Kbd>{r.key || t('settings.audio.noKey')}</Kbd>
            </dd>
          </div>
        ))}
      </dl>
      {canOpen && (
        <Button variant="secondary" className="self-start" busy={busy} onClick={choose}>
          {t(system.confirmed ? 'settings.audio.systemKeysChange' : 'settings.audio.systemKeysChoose')}
        </Button>
      )}
      <p className="text-xs text-muted">
        {!canOpen && `${t('settings.audio.systemKeysManual')} `}
        {t('settings.audio.systemKeysTip')}
      </p>
    </Section>
  )
}

function subscribeCompanion(fn: () => void): () => void {
  return companion.events.on('status', fn)
}

function companionState(): CompanionStatus {
  return companion.state
}

const COMPANION_TONE: Record<CompanionStatus, 'muted' | 'success' | 'warning' | 'danger' | 'accent'> = {
  disabled: 'muted',
  connecting: 'accent',
  connected: 'success',
  unauthorized: 'danger',
  unavailable: 'warning',
}

function CompanionSection() {
  const { t } = useTranslation()
  const device = usePrefs((s) => s.device)
  const updateDevice = usePrefs((s) => s.updateDevice)
  const status = useSyncExternalStore(subscribeCompanion, companionState, companionState)
  const [token, setToken] = useState(device.companionToken)
  return (
    <Section
      title={t('settings.audio.companion')}
      description={t('settings.audio.companionHint')}
      actions={<Tag tone={COMPANION_TONE[status]}>{t(`settings.audio.companionStatus.${status}`)}</Tag>}
    >
      <Switch label={t('settings.audio.companionEnable')} checked={device.companionEnabled} onChange={(v) => updateDevice({ companionEnabled: v })} />
      {device.companionEnabled && (
        <form
          className="flex flex-wrap items-end gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            updateDevice({ companionToken: token.trim() })
          }}
        >
          <TextField
            label={t('settings.audio.companionToken')}
            type="password"
            autoComplete="off"
            maxLength={128}
            value={token}
            hint={t('settings.audio.companionTokenHint')}
            onChange={(e) => setToken(e.target.value)}
            className="min-w-60 flex-1"
          />
          <Button type="submit" variant="secondary" disabled={token.trim() === device.companionToken}>
            {t('ui.save')}
          </Button>
        </form>
      )}
    </Section>
  )
}

// ---------------------------------------------------------------------------
// Video
// ---------------------------------------------------------------------------

export function VideoTab() {
  const { t } = useTranslation()
  const { devices, requestLabels } = useDevices()
  const cameraId = usePrefs((s) => s.device.cameraDeviceId)
  const updateDevice = usePrefs((s) => s.updateDevice)
  const [preview, setPreview] = useState(false)
  const [stream, setStream] = useState<MediaStream | null>(null)

  useEffect(() => {
    if (!preview) return
    let cancelled = false
    let opened: MediaStream | null = null
    navigator.mediaDevices
      .getUserMedia({ video: { deviceId: deviceConstraint(cameraId), width: { ideal: 1280 }, height: { ideal: 720 } }, audio: false })
      .then((s) => {
        if (cancelled) {
          s.getTracks().forEach((tr) => tr.stop())
          return
        }
        opened = s
        setStream(s)
      })
      .catch((err: unknown) => {
        if (cancelled) return
        toast(mediaErrorKey(err), 'error')
        setPreview(false)
      })
    return () => {
      cancelled = true
      opened?.getTracks().forEach((tr) => tr.stop())
      setStream(null)
    }
  }, [preview, cameraId])

  return (
    <Section title={t('settings.video.title')} description={t('settings.video.hint')}>
      {!devices.labelled && (
        <Alert tone="info">
          <span className="flex flex-wrap items-center gap-2">
            {t('settings.video.labelsHint')}
            <Button variant="secondary" onClick={() => void requestLabels('video')}>
              {t('settings.audio.allowAccess')}
            </Button>
          </span>
        </Alert>
      )}
      <SelectField
        label={t('settings.video.camera')}
        value={cameraId}
        onChange={(e) => updateDevice({ cameraDeviceId: e.target.value })}
        options={deviceOptions(devices.cameras, (i) => t('settings.video.cameraN', { n: i }), t('settings.audio.systemDefault'), cameraId)}
        className="max-w-sm"
      />
      <div className="relative aspect-video w-full max-w-xl overflow-hidden rounded-lg border border-border bg-black">
        {stream ? (
          <VideoView stream={stream} mirror label={t('settings.video.preview')} />
        ) : (
          <div className="flex h-full items-center justify-center text-sm text-muted">{t('settings.video.previewOff')}</div>
        )}
      </div>
      <div>
        <Button variant="secondary" onClick={() => setPreview((v) => !v)} aria-pressed={preview}>
          {preview ? t('settings.video.stopPreview') : t('settings.video.startPreview')}
        </Button>
      </div>
    </Section>
  )
}
