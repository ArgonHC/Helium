import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import type { ChannelView, VideoKind } from '../../api/types'
import { Permission, hasPermission } from '../../api/permissions'
import { Avatar, Button } from '../../components/ui'
import { VideoView } from '../../components/VideoView'
import { channelVoiceStates, displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useVoice } from '../../stores/voice'
import { isApiError } from '../../api/errors'

/** Participants of a voice channel with speaking indicators and video. */
export function VoiceView({ channel }: { channel: ChannelView }) {
  const { t } = useTranslation()
  const voice = useRealtime((s) => s.voice)
  const users = useRealtime((s) => s.users)
  const selfId = useRealtime((s) => s.selfId)
  const current = useVoice((s) => s.channelId)
  const levels = useVoice((s) => s.levels)
  const speaking = useVoice((s) => s.speaking)
  const videos = useVoice((s) => s.videos)
  const tracks = useVoice((s) => s.tracks)
  const localCamera = useVoice((s) => s.localCamera)
  const members = channelVoiceStates(voice, channel.id)
  const joined = current === channel.id

  // Receive every published camera and screen of the channel while joined.
  useEffect(() => {
    if (!joined) return
    const wanted: [string, VideoKind][] = []
    for (const [userId, kinds] of Object.entries(tracks)) {
      if (userId === selfId) continue
      for (const k of kinds) if (k === 'camera' || k === 'screen') wanted.push([userId, k])
    }
    for (const [userId, kind] of wanted) {
      useVoice
        .getState()
        .watchVideo(userId, kind, kind === 'screen' ? 'high' : 'medium')
        .catch((err: unknown) => console.warn('video subscription failed', err))
    }
    return () => {
      for (const [userId, kind] of wanted) void useVoice.getState().unwatchVideo(userId, kind)
    }
  }, [joined, tracks, selfId])

  const join = async () => {
    try {
      await useVoice.getState().joinChannel(channel.id)
    } catch (err) {
      const code = isApiError(err) ? err.code : ((err as { code?: string }).code ?? 'unknown')
      toast(`errors.${code}`, 'error')
    }
  }

  return (
    <section className="flex min-h-0 flex-1 flex-col" aria-label={channel.name}>
      <header className="flex h-12 shrink-0 items-center justify-between gap-3 border-b border-border px-4">
        <h1 className="font-semibold">{channel.name}</h1>
        {!joined && hasPermission(channel.permissions, Permission.Connect) && !channel.has_password && (
          <Button onClick={() => void join()}>{t('voice.join')}</Button>
        )}
      </header>
      <div className="flex-1 overflow-y-auto p-4">
        {members.length === 0 && <p className="text-center text-sm text-muted">{t('voice.empty')}</p>}
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(14rem,1fr))] gap-3">
          {members.map((vs) => {
            const user = users[vs.user_id]
            const self = vs.user_id === selfId
            const isSpeaking = self ? joined && speaking : (levels[vs.user_id] ?? 0) > 0
            const camera = self ? localCamera : videos[`${vs.user_id}/camera`]?.stream
            const screen = videos[`${vs.user_id}/screen`]?.stream
            return (
              <li
                key={vs.user_id}
                data-speaking={isSpeaking || undefined}
                className={`flex flex-col overflow-hidden rounded-lg border bg-surface-2 ${isSpeaking ? 'border-speaking' : 'border-border'}`}
              >
                <div className="relative flex aspect-video items-center justify-center bg-surface-3">
                  {screen ? (
                    <VideoView stream={screen} label={t('voice.screenOf', { name: displayName(user) })} fit="contain" />
                  ) : camera ? (
                    <VideoView stream={camera} mirror={self} label={t('voice.cameraOf', { name: displayName(user) })} />
                  ) : (
                    <Avatar name={displayName(user)} url={user?.avatar_url} size={64} speaking={isSpeaking} />
                  )}
                </div>
                <p className="flex items-center gap-2 px-3 py-2 text-sm">
                  <span className="flex-1 truncate">{displayName(user)}</span>
                  {(vs.self_mute || vs.server_mute || vs.suppressed) && <span className="text-xs text-faint">{t('voice.mutedShort')}</span>}
                  {(vs.self_deaf || vs.server_deaf) && <span className="text-xs text-faint">{t('voice.deafenedShort')}</span>}
                </p>
              </li>
            )
          })}
        </ul>
      </div>
    </section>
  )
}
