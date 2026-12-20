// Account panel at the bottom of the sidebar: avatar, presence, mute,
// deafen, settings and sign-out.

import { useTranslation } from 'react-i18next'
import { updateMe } from '../../api/me'
import type { PresencePreference } from '../../api/types'
import { IconButton } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { displayName, useRealtime } from '../../stores/realtime'
import { useSession } from '../../stores/session'
import { toast } from '../../stores/toasts'
import { useUi } from '../../stores/ui'
import { useVoice } from '../../stores/voice'
import { UserAvatar } from './UserAvatar'

const PRESENCES: PresencePreference[] = ['online', 'away', 'dnd', 'invisible']

export function UserPanel() {
  const { t } = useTranslation()
  const user = useSession((s) => s.user)
  const live = useRealtime((s) => (user ? s.users[user.id] : undefined))
  const selfMute = useVoice((s) => s.selfMute)
  const selfDeaf = useVoice((s) => s.selfDeaf)
  const speaking = useVoice((s) => s.speaking && s.channelId !== null)
  if (!user) return null
  const setPresence = (presence: PresencePreference) => {
    updateMe({ presence })
      .then((u) => useSession.getState().setUser(u))
      .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
  }
  return (
    <section aria-label={t('app.account')} className="flex min-h-footer shrink-0 items-center gap-2 border-t border-border px-2 py-2">
      <button
        type="button"
        aria-label={t('settings.open')}
        title={t('settings.open')}
        onClick={() => useUi.getState().openSettings('account')}
        className="rounded-full"
      >
        <UserAvatar name={displayName(user)} url={live?.avatar_url} size={32} presence={live?.presence} speaking={speaking} />
      </button>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{displayName(user)}</p>
        <select
          aria-label={t('presence.label')}
          value={user.presence}
          onChange={(e) => setPresence(e.target.value as PresencePreference)}
          className="max-w-full rounded bg-transparent text-xs text-muted hover:text-text"
        >
          {PRESENCES.map((p) => (
            <option key={p} value={p}>
              {t(`presence.${p}`)}
            </option>
          ))}
        </select>
      </div>
      <IconButton
        icon={selfMute ? 'micOff' : 'mic'}
        size="sm"
        tone={selfMute ? 'danger' : 'default'}
        pressed={selfMute}
        label={selfMute ? t('voice.unmute') : t('voice.mute')}
        onClick={() => useVoice.getState().toggleMute()}
      />
      <IconButton
        icon={selfDeaf ? 'headphonesOff' : 'headphones'}
        size="sm"
        tone={selfDeaf ? 'danger' : 'default'}
        pressed={selfDeaf}
        label={selfDeaf ? t('voice.undeafen') : t('voice.deafen')}
        onClick={() => useVoice.getState().toggleDeaf()}
      />
      <IconButton icon="settings" size="sm" label={t('settings.title')} onClick={() => useUi.getState().openSettings()} />
      <IconButton icon="logout" size="sm" label={t('auth.signOut')} onClick={() => useUi.getState().openModal({ kind: 'signOut' })} />
    </section>
  )
}
