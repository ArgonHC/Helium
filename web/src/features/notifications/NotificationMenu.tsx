// Notification menu of a channel or DM: mute for a while or until turned
// on again, and (channels) which messages notify.

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { conversationKey, type Conversation } from '../../api/chat'
import type { NotificationChange } from '../../api/notifications'
import { IconButton } from '../../components/ui'
import { Menu, MenuGroup, MenuItem, MenuRadioItem, MenuSeparator } from '../../components/Menu'
import type { MenuAnchor } from '../../components/useMenu'
import { useRealtime } from '../../stores/realtime'
import { LEVELS, MUTE_DURATIONS, muteEndText, updateNotifications } from './actions'

export interface NotificationMenuProps {
  conversation: Conversation
  anchor: MenuAnchor
  onClose: () => void
  label: string
  ignore?: HTMLElement | null
}

export function NotificationMenu({ conversation, anchor, onClose, label, ignore }: NotificationMenuProps) {
  const { t, i18n } = useTranslation()
  const setting = useRealtime((s) => s.notifications[conversationKey(conversation)])
  const [now] = useState(() => Date.now())
  // Timed mutes that ran out are dropped from the store (see tick()).
  const muted = !!setting?.muted
  const level = setting?.level ?? 'default'
  const change = (c: Partial<NotificationChange>) =>
    void updateNotifications(conversation, { level, muted, muted_until: muted ? (setting?.muted_until ?? null) : null, ...c })
  return (
    <Menu anchor={anchor} onClose={onClose} label={label} ignore={ignore} width="w-64">
      {muted ? (
        <MenuGroup
          label={
            setting?.muted_until ? t('notifications.mutedUntil', { time: muteEndText(setting.muted_until, now, i18n.language) }) : t('notifications.muted')
          }
        >
          <MenuItem icon="bell" label={t('notifications.unmute')} onSelect={() => change({ muted: false, muted_until: null })} />
        </MenuGroup>
      ) : (
        <MenuGroup label={t('notifications.mute')}>
          {MUTE_DURATIONS.map((d) => (
            <MenuItem
              key={d.key}
              label={t(`notifications.muteFor.${d.key}`)}
              onSelect={() => change({ muted: true, muted_until: d.minutes ? new Date(Date.now() + d.minutes * 60_000).toISOString() : null })}
            />
          ))}
        </MenuGroup>
      )}
      {conversation.kind === 'channel' && (
        <>
          <MenuSeparator />
          <MenuGroup label={t('notifications.levelTitle')}>
            {LEVELS.map((l) => (
              <MenuRadioItem
                key={l}
                label={t(`notifications.levels.${l}`)}
                hint={t(`notifications.levelHints.${l}`)}
                checked={level === l}
                onSelect={() => change({ level: l })}
              />
            ))}
          </MenuGroup>
        </>
      )}
    </Menu>
  )
}

/** Header button that opens the notification menu and shows the mute state. */
export function NotificationButton({ conversation, name }: { conversation: Conversation; name: string }) {
  const { t } = useTranslation()
  const muted = useRealtime((s) => !!s.notifications[conversationKey(conversation)]?.muted)
  const [anchor, setAnchor] = useState<MenuAnchor | null>(null)
  const [button, setButton] = useState<HTMLButtonElement | null>(null)
  return (
    <>
      <IconButton
        ref={setButton}
        icon={muted ? 'bellOff' : 'bell'}
        label={muted ? t('notifications.settingsMuted', { name }) : t('notifications.settings', { name })}
        tone={anchor ? 'active' : 'default'}
        aria-haspopup="menu"
        aria-expanded={!!anchor}
        onClick={(e) => {
          const rect = e.currentTarget.getBoundingClientRect()
          setAnchor((cur) => (cur ? null : { rect }))
        }}
      />
      {anchor && (
        <NotificationMenu
          conversation={conversation}
          anchor={anchor}
          onClose={() => setAnchor(null)}
          label={t('notifications.settings', { name })}
          ignore={button}
        />
      )}
    </>
  )
}
