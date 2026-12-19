// Soundboard in voice: the button in the voice controls, the popover with
// the sounds (play to the channel, preview, own volume), the tag shown while
// a member plays a sound, and the volume slider of the audio settings.

import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { Sound } from '../../../api/apps'
import { Slider } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { IconButton, Spinner } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { usePrefs } from '../../../stores/prefs'
import { useRealtime } from '../../../stores/realtime'
import { toast } from '../../../stores/toasts'
import { useVoice } from '../../../stores/voice'
import { useApp, useAppAllowed } from '../apps'
import { stopClips } from './player'
import { cooldownLeft, filterSounds, formatSoundDuration, SOUND_MANAGE, SOUND_PLAY, SOUNDBOARD_APP, type SoundboardSettings } from './settings'
import { SoundLibraryDialog } from './SoundLibrary'
import { ensureSounds, playInChannel, previewSound, usePlayingSound, useSoundboard, useSoundboardSettings } from './store'

const WIDTH = 400
const HEIGHT = 440

/** The soundboard button of the voice controls (hidden without permission). */
export function SoundboardButton({ size = 'lg', className = '' }: { size?: 'md' | 'lg'; className?: string }) {
  const { t } = useTranslation()
  const settings = useSoundboardSettings()
  const canPlay = useAppAllowed(SOUNDBOARD_APP, SOUND_PLAY)
  const canManage = useAppAllowed(SOUNDBOARD_APP, SOUND_MANAGE)
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const [library, setLibrary] = useState(false)
  if (!settings || (!canPlay && !canManage)) return null
  return (
    <>
      <IconButton
        icon="music"
        size={size}
        tone={anchor ? 'success' : 'active'}
        pressed={!!anchor}
        aria-haspopup="dialog"
        label={t('apps.soundboard.open')}
        className={className}
        onClick={(e) => setAnchor(anchor ? null : e.currentTarget)}
      />
      {anchor && (
        <SoundboardPopover
          anchor={anchor}
          settings={settings}
          canPlay={canPlay}
          canManage={canManage}
          onManage={() => {
            setAnchor(null)
            setLibrary(true)
          }}
          onClose={() => setAnchor(null)}
        />
      )}
      {library && <SoundLibraryDialog onClose={() => setLibrary(false)} />}
    </>
  )
}

/** Re-renders while the own cooldown runs and returns the seconds left. */
function useCooldown(limit: number): number {
  const until = useSoundboard((s) => s.cooldownUntil)
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const tick = () => {
      const t = Date.now()
      setNow(t)
      if (t >= until) clearInterval(timer)
    }
    const timer = setInterval(tick, 250)
    const first = setTimeout(tick, 0)
    return () => {
      clearInterval(timer)
      clearTimeout(first)
    }
  }, [until])
  return Math.min(cooldownLeft(until, now), limit)
}

function SoundboardPopover({
  anchor,
  settings,
  canPlay,
  canManage,
  onManage,
  onClose,
}: {
  anchor: HTMLElement
  settings: SoundboardSettings
  canPlay: boolean
  canManage: boolean
  onManage: () => void
  onClose: () => void
}) {
  const { t, i18n } = useTranslation()
  const ref = useRef<HTMLDivElement>(null)
  const sounds = useSoundboard((s) => s.sounds)
  const loadedAt = useSoundboard((s) => s.loadedAt)
  const loadFailed = useSoundboard((s) => s.loadFailed)
  const channelId = useVoice((s) => s.channelId)
  const self = useRealtime((s) => (s.selfId ? s.voice[s.selfId] : undefined))
  const volume = usePrefs((s) => s.synced.soundboardVolume)
  const update = usePrefs((s) => s.update)
  const [query, setQuery] = useState('')
  const [busy, setBusy] = useState<string | null>(null)
  const wait = useCooldown(settings.cooldown_seconds)
  const closeRef = useRef(onClose)
  useEffect(() => {
    closeRef.current = onClose
  }, [onClose])

  useEffect(() => ensureSounds(), [])

  // Place the popover above or below its button, inside the viewport.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const rect = anchor.getBoundingClientRect()
    const vw = window.innerWidth
    const vh = window.innerHeight
    const w = Math.min(WIDTH, vw - 16)
    const h = Math.min(HEIGHT, vh - 16)
    let y = rect.top - h - 6
    if (y < 8) y = Math.min(rect.bottom + 6, vh - h - 8)
    const x = Math.min(Math.max(8, rect.left + rect.width / 2 - w / 2), vw - w - 8)
    el.style.width = `${w}px`
    el.style.height = `${h}px`
    el.style.left = `${Math.round(x)}px`
    el.style.top = `${Math.round(Math.max(8, y))}px`
    el.style.visibility = 'visible'
  }, [anchor])

  useEffect(() => {
    const el = ref.current
    el?.querySelector<HTMLElement>('input')?.focus()
    const onPointer = (e: PointerEvent) => {
      const target = e.target as Node
      if (el?.contains(target) || anchor.contains(target)) return
      closeRef.current()
    }
    const onResize = () => closeRef.current()
    document.addEventListener('pointerdown', onPointer, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      window.removeEventListener('resize', onResize)
      if (el?.contains(document.activeElement) || document.activeElement === document.body) {
        if (anchor.isConnected) anchor.focus()
      }
    }
  }, [anchor])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      onClose()
    }
  }

  const muted = !!self && (self.server_mute || self.suppressed)
  const blocked = !canPlay ? 'noPermission' : !channelId ? 'notInVoice' : muted ? 'muted' : null
  const shown = filterSounds(sounds, query)

  const play = async (sound: Sound) => {
    setBusy(sound.id)
    try {
      await playInChannel(sound, settings)
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setBusy(null)
    }
  }

  const preview = (sound: Sound) => {
    previewSound(sound).catch(() => toast('apps.soundboard.previewFailed', 'error'))
  }

  return (
    <div
      ref={ref}
      role="dialog"
      aria-label={t('apps.soundboard.title')}
      onKeyDown={onKeyDown}
      style={{ position: 'fixed', left: 0, top: 0, visibility: 'hidden' }}
      className="z-50 flex flex-col overflow-hidden rounded-lg border border-border bg-surface-2 text-sm shadow-xl"
    >
      <div className="flex items-center gap-2 border-b border-border px-3 py-2">
        <Icon name="music" size={16} className="text-muted" />
        <h2 className="flex-1 font-semibold">{t('apps.soundboard.title')}</h2>
        <IconButton icon="volumeOff" size="sm" label={t('apps.soundboard.stopAll')} onClick={stopClips} />
        {canManage && <IconButton icon="settings" size="sm" label={t('apps.soundboard.manage')} onClick={onManage} />}
        <IconButton icon="close" size="sm" label={t('ui.close')} onClick={onClose} />
      </div>
      <div className="px-3 pt-2">
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t('apps.soundboard.search')}
          aria-label={t('apps.soundboard.search')}
          className="w-full rounded-md border border-border bg-surface px-2.5 py-1.5 text-sm placeholder:text-faint focus:border-accent focus:outline-none"
        />
      </div>
      {blocked ? (
        <p className="mx-3 mt-2 rounded-md bg-surface-3 px-2.5 py-1.5 text-xs text-muted">{t(`apps.soundboard.blocked.${blocked}`)}</p>
      ) : wait > 0 ? (
        <p className="mx-3 mt-2 rounded-md bg-surface-3 px-2.5 py-1.5 text-xs text-muted" aria-live="polite">
          {t('apps.soundboard.cooldown', { count: wait })}
        </p>
      ) : null}
      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        {loadedAt === 0 && !loadFailed ? (
          <div className="flex justify-center py-6">
            <Spinner label={t('app.loading')} />
          </div>
        ) : loadFailed && sounds.length === 0 ? (
          <p className="py-6 text-center text-muted">{t('apps.soundboard.loadFailed')}</p>
        ) : sounds.length === 0 ? (
          <p className="py-6 text-center text-muted">{t(canManage ? 'apps.soundboard.emptyManage' : 'apps.soundboard.empty')}</p>
        ) : shown.length === 0 ? (
          <p className="py-6 text-center text-muted">{t('apps.soundboard.noMatch')}</p>
        ) : (
          <ul className="grid grid-cols-2 gap-2" aria-label={t('apps.soundboard.sounds')}>
            {shown.map((sound) => (
              <li key={sound.id} className="group relative">
                <button
                  type="button"
                  disabled={!!blocked || wait > 0 || busy !== null}
                  onClick={() => void play(sound)}
                  title={t('apps.soundboard.playTitle', { name: sound.name, duration: formatSoundDuration(sound.duration_ms, i18n.language) })}
                  className="flex h-12 w-full items-center gap-2 rounded-md border border-border bg-surface px-2.5 pr-9 text-left transition-colors hover:border-accent hover:bg-surface-3 disabled:cursor-not-allowed disabled:opacity-60 disabled:hover:border-border disabled:hover:bg-surface"
                >
                  <span className="font-emoji w-6 shrink-0 text-center text-lg leading-none" aria-hidden="true">
                    {sound.emoji ?? <Icon name="music" size={16} className="inline text-faint" />}
                  </span>
                  <span className="min-w-0 flex-1 truncate">{sound.name}</span>
                  {busy === sound.id && <Spinner small />}
                </button>
                <IconButton
                  icon="headphones"
                  size="sm"
                  label={t('apps.soundboard.preview', { name: sound.name })}
                  className="absolute top-1/2 right-1 -translate-y-1/2 opacity-60 group-hover:opacity-100 focus-visible:opacity-100"
                  onClick={() => preview(sound)}
                />
              </li>
            ))}
          </ul>
        )}
      </div>
      <div className="border-t border-border px-3 py-2">
        <Slider
          label={t('apps.soundboard.volume')}
          min={0}
          max={100}
          step={5}
          value={volume}
          display={volume === 0 ? t('apps.soundboard.volumeOff') : `${volume} %`}
          onChange={(v) => update({ soundboardVolume: v })}
        />
      </div>
    </div>
  )
}

/** Shows the sound a member is playing (voice stage tile, voice list). */
export function SoundboardTag({ userId, compact = false }: { userId: string; compact?: boolean }) {
  const { t } = useTranslation()
  const playing = usePlayingSound(userId)
  if (!playing) return null
  const label = t('apps.soundboard.playing', { name: playing.name })
  if (compact) {
    return (
      <span title={label} className="inline-flex shrink-0 text-accent">
        <Icon name="music" size={12} />
        <span className="sr-only">{label}</span>
      </span>
    )
  }
  return (
    <span title={label} className="inline-flex max-w-full items-center gap-1 rounded-full bg-black/60 px-2 py-0.5 text-xs text-white shadow">
      {playing.emoji ? (
        <span className="font-emoji leading-none" aria-hidden="true">
          {playing.emoji}
        </span>
      ) : (
        <Icon name="music" size={12} />
      )}
      <span className="truncate">{playing.name}</span>
      <span className="sr-only">{label}</span>
    </span>
  )
}

/** The listener's soundboard volume (audio settings, while the app is on). */
export function SoundboardVolumeSlider() {
  const { t } = useTranslation()
  const app = useApp(SOUNDBOARD_APP)
  const volume = usePrefs((s) => s.synced.soundboardVolume)
  const update = usePrefs((s) => s.update)
  if (!app) return null
  return (
    <Slider
      label={t('apps.soundboard.volume')}
      hint={t('apps.soundboard.volumeHint')}
      min={0}
      max={100}
      step={5}
      value={volume}
      display={volume === 0 ? t('apps.soundboard.volumeOff') : `${volume} %`}
      onChange={(v) => update({ soundboardVolume: v })}
    />
  )
}
