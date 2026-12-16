import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Avatar, Button } from '../../components/ui'
import { VideoView } from '../../components/VideoView'
import { useCalls } from '../../stores/calls'
import { displayName, useRealtime } from '../../stores/realtime'

function useElapsed(since: number | null): string {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!since) return
    const id = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(id)
  }, [since])
  if (!since) return ''
  const s = Math.max(0, Math.floor((now - since) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

/** Incoming call prompts and the active direct call. */
export function CallLayer() {
  const { t } = useTranslation()
  const incoming = useCalls((s) => s.incoming)
  const call = useCalls((s) => s.call)
  const users = useRealtime((s) => s.users)
  const elapsed = useElapsed(call?.connectedAt ?? null)
  const first = incoming[0]

  return (
    <>
      {first && (
        <div role="alertdialog" aria-label={t('call.incoming')} className="fixed top-4 left-1/2 z-40 w-80 -translate-x-1/2 rounded-xl border border-border bg-surface p-4 shadow-2xl">
          <div className="flex items-center gap-3">
            <Avatar name={displayName(users[first.from])} url={users[first.from]?.avatar_url} size={40} />
            <div className="min-w-0">
              <p className="font-medium">{displayName(users[first.from])}</p>
              <p className="text-sm text-muted">{first.video ? t('call.incomingVideo') : t('call.incoming')}</p>
            </div>
          </div>
          <div className="mt-3 flex gap-2">
            <Button className="flex-1" onClick={() => void useCalls.getState().accept(first.call_id, false)}>
              {t('call.accept')}
            </Button>
            {first.video && (
              <Button variant="secondary" className="flex-1" onClick={() => void useCalls.getState().accept(first.call_id, true)}>
                {t('call.acceptVideo')}
              </Button>
            )}
            <Button variant="danger" className="flex-1" onClick={() => useCalls.getState().decline(first.call_id)}>
              {t('call.decline')}
            </Button>
          </div>
        </div>
      )}
      {call && (
        <section aria-label={t('call.active')} className="border-b border-border bg-surface-2 px-4 py-2">
          <div className="flex items-center gap-3">
            <Avatar name={displayName(users[call.peerId])} url={users[call.peerId]?.avatar_url} size={32} />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium">{displayName(users[call.peerId])}</p>
              <p className="text-xs text-muted">{call.phase === 'connected' ? elapsed : t(`call.phase.${call.phase}`)}</p>
            </div>
            <Button variant={call.muted ? 'danger' : 'secondary'} className="px-3 py-1 text-xs" onClick={() => useCalls.getState().toggleMute()}>
              {call.muted ? t('voice.unmute') : t('voice.mute')}
            </Button>
            <Button variant="secondary" className="px-3 py-1 text-xs" onClick={() => void useCalls.getState().toggleCamera()}>
              {call.localVideo ? t('voice.cameraOff') : t('voice.cameraOn')}
            </Button>
            <Button variant="danger" className="px-3 py-1 text-xs" onClick={() => void useCalls.getState().hangup()}>
              {t('call.hangup')}
            </Button>
          </div>
          {(call.remoteVideo || call.localVideo) && (
            <div className="mt-2 flex gap-2">
              {call.remoteVideo && (
                <div className="aspect-video w-72 overflow-hidden rounded-md">
                  <VideoView stream={call.remoteVideo} label={t('voice.cameraOf', { name: displayName(users[call.peerId]) })} />
                </div>
              )}
              {call.localVideo && (
                <div className="aspect-video w-40 overflow-hidden rounded-md">
                  <VideoView stream={call.localVideo} mirror label={t('call.you')} />
                </div>
              )}
            </div>
          )}
        </section>
      )}
    </>
  )
}
