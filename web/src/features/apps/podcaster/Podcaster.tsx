// Podcaster in the voice UI: the record button of the voice controls, the
// dialog that starts a recording, the banner of a recorded channel and the
// REC tag next to recorded channels.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { startRecording, stopRecording, type ActiveRecording } from '../../../api/apps'
import { isApiError } from '../../../api/errors'
import { Dialog } from '../../../components/Dialog'
import { Icon } from '../../../components/icons'
import { Alert, Button, IconButton, TextField } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { displayName, useRealtime } from '../../../stores/realtime'
import { toast } from '../../../stores/toasts'
import { useVoice } from '../../../stores/voice'
import { useAppAllowed } from '../apps'
import { canStopRecording, elapsedMs, formatClock, formatMinutes, MAX_TITLE, PERM_RECORD, PERM_RECORDINGS, PODCASTER_APP } from './settings'
import { useChannelRecording, usePodcasterSettings } from './store'
import { useNow } from './useNow'

/** Whether the signed-in member may stop a running recording. */
function useCanStop(rec: ActiveRecording | null): boolean {
  const selfId = useRealtime((s) => s.selfId)
  const voiceChannel = useVoice((s) => s.channelId)
  const mayRecord = useAppAllowed(PODCASTER_APP, PERM_RECORD)
  const mayManage = useAppAllowed(PODCASTER_APP, PERM_RECORDINGS)
  return !!rec && canStopRecording(rec, selfId, voiceChannel, mayRecord, mayManage)
}

async function stop(rec: ActiveRecording): Promise<void> {
  try {
    await stopRecording(rec.id)
  } catch (err) {
    toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
  }
}

/**
 * Record button of the voice controls (members with the record permission):
 * starts a recording of the own voice channel, or stops the running one.
 */
export function RecordButton({ size = 'lg', className = '' }: { size?: 'md' | 'lg'; className?: string }) {
  const { t } = useTranslation()
  const settings = usePodcasterSettings()
  const mayRecord = useAppAllowed(PODCASTER_APP, PERM_RECORD)
  const channelId = useVoice((s) => s.channelId)
  const e2ee = useRealtime((s) => (channelId ? !!s.channels[channelId]?.e2ee_enabled : false))
  const rec = useChannelRecording(channelId)
  const canStop = useCanStop(rec)
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  if (!settings || !channelId || (!mayRecord && !(rec && canStop))) return null
  if (rec) {
    return (
      <IconButton
        icon="record"
        size={size}
        tone="danger"
        pressed
        disabled={!canStop || busy}
        label={t('apps.podcaster.stop')}
        className={className}
        onClick={() => {
          setBusy(true)
          void stop(rec).finally(() => setBusy(false))
        }}
      />
    )
  }
  return (
    <>
      <IconButton
        icon="record"
        size={size}
        tone="active"
        pressed={false}
        disabled={e2ee}
        label={e2ee ? t('apps.podcaster.e2eeBlocked') : t('apps.podcaster.start')}
        className={className}
        onClick={() => setOpen(true)}
      />
      {open && <StartRecordingDialog channelId={channelId} maxMinutes={settings.max_duration_minutes} onClose={() => setOpen(false)} />}
    </>
  )
}

function StartRecordingDialog({ channelId, maxMinutes, onClose }: { channelId: string; maxMinutes: number; onClose: () => void }) {
  const { t } = useTranslation()
  const channel = useRealtime((s) => s.channels[channelId])
  const [title, setTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await startRecording(channelId, title)
      onClose()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }
  return (
    <Dialog
      title={t('apps.podcaster.startTitle', { name: channel?.name ?? '' })}
      description={t('apps.podcaster.startText')}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="podcaster-start" variant="danger" busy={busy}>
            <Icon name="record" size={16} />
            {t('apps.podcaster.start')}
          </Button>
        </>
      }
    >
      <form id="podcaster-start" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField
          label={t('apps.podcaster.titleLabel')}
          hint={t('apps.podcaster.titleHint')}
          value={title}
          maxLength={MAX_TITLE}
          placeholder={channel?.name}
          error={error?.field === 'title' ? error.text : null}
          onChange={(e) => setTitle(e.target.value)}
          data-autofocus
        />
        <Alert tone="info">
          {t('apps.podcaster.startNotice', {
            limit: formatMinutes(t, maxMinutes),
          })}
        </Alert>
        {error && error.field !== 'title' && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

/** Red banner of a recorded channel on its voice stage, visible to everyone. */
export function RecordingBanner({ channelId }: { channelId: string }) {
  const { t } = useTranslation()
  const rec = useChannelRecording(channelId)
  const starter = useRealtime((s) => (rec?.started_by ? s.users[rec.started_by] : undefined))
  const canStop = useCanStop(rec)
  const now = useNow(!!rec)
  const [busy, setBusy] = useState(false)
  if (!rec) return null
  return (
    <div role="status" className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1 border-b border-danger/40 bg-danger/15 px-4 py-2 text-sm">
      <span className="flex items-center gap-2 font-semibold text-danger">
        <span className="h-2.5 w-2.5 animate-pulse rounded-full bg-danger" aria-hidden="true" />
        {t('apps.podcaster.recordingNow')}
        <span className="font-mono tabular-nums">{formatClock(elapsedMs(rec, now))}</span>
      </span>
      <span className="min-w-0 flex-1 truncate text-text">
        {rec.title ? `${rec.title} · ` : ''}
        {t('apps.podcaster.startedBy', { name: displayName(starter) })}
      </span>
      {canStop && (
        <Button
          variant="danger"
          className="px-3 py-1"
          busy={busy}
          onClick={() => {
            setBusy(true)
            void stop(rec).finally(() => setBusy(false))
          }}
        >
          {t('apps.podcaster.stop')}
        </Button>
      )}
    </div>
  )
}

/** "REC" tag next to a recorded channel (sidebar, voice panel). */
export function RecordingTag({ channelId }: { channelId: string }) {
  const { t } = useTranslation()
  const rec = useChannelRecording(channelId)
  if (!rec) return null
  return (
    <span
      title={t('apps.podcaster.recordingNow')}
      className="inline-flex shrink-0 items-center gap-1 rounded bg-danger px-1 py-px text-[10px] leading-none font-bold tracking-wide text-white"
    >
      <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-white" aria-hidden="true" />
      REC
      <span className="sr-only">{t('apps.podcaster.recordingNow')}</span>
    </span>
  )
}
