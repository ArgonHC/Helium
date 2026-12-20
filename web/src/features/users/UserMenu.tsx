// Context menu for a user: profile, direct message, call, local volume and
// moderation actions (server mute/deafen, move, disconnect, timeout, kick,
// ban).

import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { liftTimeout, setVoiceRestrictions, voiceKick } from '../../api/moderation'
import { Permission, hasPermission } from '../../api/permissions'
import { Slider } from '../../components/form'
import { Menu, MenuCheckboxItem, MenuItem, MenuSection, MenuSeparator } from '../../components/Menu'
import type { MenuAnchor } from '../../components/useMenu'
import { apiErrorText } from '../../i18n'
import { useCalls } from '../../stores/calls'
import { usePrefs } from '../../stores/prefs'
import { displayName, timeoutEnd, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useUi } from '../../stores/ui'
import { useVoice } from '../../stores/voice'
import { RaidMenuItems } from '../apps/raid/RaidRoles'
import { moderationRights, openDirectMessage } from './actions'

const DEFAULT_VOLUME = { volume: 100, muted: false }

export function UserMenu({ userId, anchor, onClose, ignore }: { userId: string; anchor: MenuAnchor; onClose: () => void; ignore?: HTMLElement | null }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useRealtime((s) => s.users[userId])
  const selfId = useRealtime((s) => s.selfId)
  const permissions = useRealtime((s) => s.permissions)
  const voiceState = useRealtime((s) => s.voice[userId])
  const myChannel = useVoice((s) => s.channelId)
  const volume = usePrefs((s) => s.volumes[userId]) ?? DEFAULT_VOLUME
  const inCall = useCalls((s) => s.call !== null)
  const self = userId === selfId
  const rights = moderationRights(userId)
  const name = displayName(user)
  const sameChannel = !self && !!myChannel && voiceState?.channel_id === myChannel
  const openModal = useUi.getState().openModal

  const fail = (err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })

  const message = () => {
    openDirectMessage(userId)
      .then((id) => navigate(`/dms/${id}`))
      .catch(fail)
  }

  const call = (video: boolean) => {
    void useCalls.getState().startCall(userId, video)
  }

  const restrict = (change: { server_mute?: boolean; server_deaf?: boolean }) => {
    setVoiceRestrictions(userId, change).catch(fail)
  }

  const canMessage = !self && hasPermission(permissions, Permission.DirectMessages) && !!user && !user.is_remote
  const canCall = !self && hasPermission(permissions, Permission.P2PCalls) && !!user && !user.is_remote && user.presence !== 'offline' && !inCall
  const moderation = rights.mute || rights.deafen || rights.move || rights.disconnect || rights.timeout || rights.kick || rights.ban || rights.manageUsers
  const timedOut = timeoutEnd(user) !== null

  return (
    <Menu anchor={anchor} onClose={onClose} label={t('users.menu', { name })} ignore={ignore} width="w-64">
      <MenuSection>
        <p className="truncate font-medium text-text">{name}</p>
        {user && <p className="truncate text-xs text-muted">@{user.username}</p>}
      </MenuSection>
      <MenuItem icon="user" label={t('users.profile')} onSelect={() => openModal({ kind: 'profile', userId })} />
      {canMessage && <MenuItem icon="message" label={t('users.message')} onSelect={message} />}
      {canCall && <MenuItem icon="phone" label={t('call.start')} onSelect={() => call(false)} />}
      {canCall && <MenuItem icon="camera" label={t('call.startVideo')} onSelect={() => call(true)} />}
      {sameChannel && (
        <>
          <MenuSeparator />
          <MenuSection label={t('users.volume')}>
            <Slider
              label={t('users.volumeOf', { name })}
              hideLabel
              min={0}
              max={200}
              step={5}
              value={volume.volume}
              display={`${volume.volume} %`}
              onChange={(v) => usePrefs.getState().setVolume(userId, { volume: v, muted: volume.muted })}
            />
          </MenuSection>
          <MenuCheckboxItem
            label={t('users.muteLocally')}
            checked={volume.muted}
            onChange={(muted) => usePrefs.getState().setVolume(userId, { volume: volume.volume, muted })}
          />
        </>
      )}
      {voiceState && <RaidMenuItems userId={userId} />}
      {moderation && (
        <>
          <MenuSeparator />
          {rights.mute && voiceState && (
            <MenuCheckboxItem label={t('moderation.serverMute')} checked={voiceState.server_mute} onChange={(v) => restrict({ server_mute: v })} />
          )}
          {rights.deafen && voiceState && (
            <MenuCheckboxItem label={t('moderation.serverDeafen')} checked={voiceState.server_deaf} onChange={(v) => restrict({ server_deaf: v })} />
          )}
          {rights.move && <MenuItem icon="arrowDown" label={t('moderation.moveTo')} onSelect={() => openModal({ kind: 'move', userId })} />}
          {rights.disconnect && (
            <MenuItem
              icon="phoneOff"
              label={t('moderation.disconnect')}
              onSelect={() => {
                voiceKick(userId)
                  .then(() => toast('moderation.disconnected', 'success', { name }))
                  .catch(fail)
              }}
            />
          )}
          {rights.timeout && !timedOut && <MenuItem icon="hourglass" label={t('moderation.timeout')} onSelect={() => openModal({ kind: 'timeout', userId })} />}
          {rights.timeout && timedOut && (
            <MenuItem
              icon="hourglass"
              label={t('moderation.liftTimeout')}
              onSelect={() => {
                liftTimeout(userId)
                  .then(() => toast('moderation.timeoutLifted', 'success', { name }))
                  .catch(fail)
              }}
            />
          )}
          {rights.kick && <MenuItem icon="logout" tone="danger" label={t('moderation.kick')} onSelect={() => openModal({ kind: 'kick', userId })} />}
          {rights.ban && <MenuItem icon="ban" tone="danger" label={t('moderation.ban')} onSelect={() => openModal({ kind: 'ban', userId })} />}
          {rights.manageUsers && (
            <MenuItem icon="settings" label={t('users.manage')} onSelect={() => navigate(`/admin/users?user=${encodeURIComponent(userId)}`)} />
          )}
        </>
      )}
      <MenuSeparator />
      <MenuItem
        icon="copy"
        label={t('users.copyId')}
        onSelect={() => {
          void navigator.clipboard?.writeText(userId).then(() => toast('ui.copied', 'success'))
        }}
      />
    </Menu>
  )
}
