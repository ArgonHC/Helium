// Voice connection panel at the bottom of the sidebar: connection state,
// channel, network statistics, E2EE status and quick media controls.

import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { Icon } from '../../components/icons'
import { IconButton } from '../../components/ui'
import { useRealtime } from '../../stores/realtime'
import { useVoice } from '../../stores/voice'
import { RecordingTag } from '../apps/podcaster/Podcaster'
import { SoundboardButton } from '../apps/soundboard/Soundboard'

function qualityTone(rtt: number | null | undefined, loss: number | null | undefined): string {
  if ((rtt ?? 0) > 250 || (loss ?? 0) > 5) return 'text-danger'
  if ((rtt ?? 0) > 120 || (loss ?? 0) > 1) return 'text-warning'
  return 'text-success'
}

export function VoicePanel() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const channelId = useVoice((s) => s.channelId)
  const phase = useVoice((s) => s.phase)
  const stats = useVoice((s) => s.stats)
  const join = useVoice((s) => s.join)
  const camera = useVoice((s) => s.localCamera)
  const screen = useVoice((s) => s.localScreen)
  const e2ee = useVoice((s) => s.e2ee)
  const channel = useRealtime((s) => (channelId ? s.channels[channelId] : undefined))
  if (!channelId) return null
  const v = useVoice.getState()
  const connected = phase === 'connected'
  const screenSupported = typeof navigator.mediaDevices?.getDisplayMedia === 'function'
  return (
    <section aria-label={t('voice.panel')} className="border-t border-border bg-surface-2 px-3 py-2 text-sm">
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <p className={`flex items-center gap-1.5 font-medium ${connected ? qualityTone(stats?.rttMs, stats?.lossPercent) : 'text-warning'}`}>
            <Icon name="activity" size={14} />
            {t(`voice.phase.${phase}`)}
          </p>
          <div className="flex min-w-0 items-center gap-1.5">
            <button type="button" className="min-w-0 truncate text-xs text-muted hover:text-text hover:underline" onClick={() => navigate(`/channels/${channelId}`)}>
              {channel?.name ?? ''}
            </button>
            <RecordingTag channelId={channelId} />
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <SoundboardButton size="md" />
          <IconButton icon="phoneOff" tone="danger" label={t('voice.leave')} onClick={() => void v.leave()} />
        </div>
      </div>
      {stats && (
        <p className="mt-1 text-[11px] text-faint tabular-nums" title={t('voice.statsTitle')}>
          {t('voice.stats', {
            rtt: stats.rttMs ?? '–',
            loss: stats.lossPercent ?? 0,
            jitter: stats.jitterMs ?? '–',
            type: stats.localCandidate ?? '–',
          })}
        </p>
      )}
      {e2ee && (
        <p className={`mt-1 flex items-start gap-1 text-[11px] ${e2ee.status === 'failed' ? 'text-danger' : 'text-faint'}`}>
          <Icon name="shieldCheck" size={12} className="mt-px" />
          <span>
            {t(`voice.e2ee.${e2ee.status}`)}
            {e2ee.safetyCode && <span className="block font-mono text-text">{e2ee.safetyCode}</span>}
          </span>
        </p>
      )}
      {(join?.can_video || (join?.can_screen && screenSupported)) && (
        <div className="mt-2 flex gap-1">
          {join?.can_video && (
            <IconButton
              icon={camera ? 'camera' : 'cameraOff'}
              tone={camera ? 'active' : 'default'}
              pressed={!!camera}
              label={camera ? t('voice.cameraOff') : t('voice.cameraOn')}
              className="flex-1"
              onClick={() => void (camera ? v.stopCamera() : v.startCamera())}
            />
          )}
          {join?.can_screen && screenSupported && (
            <IconButton
              icon={screen ? 'screenOff' : 'screen'}
              tone={screen ? 'active' : 'default'}
              pressed={!!screen}
              label={screen ? t('voice.screenOff') : t('voice.screenOn')}
              className="flex-1"
              onClick={() => void (screen ? v.stopScreen() : v.startScreen())}
            />
          )}
        </div>
      )}
    </section>
  )
}
