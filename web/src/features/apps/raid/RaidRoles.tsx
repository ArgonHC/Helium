// Raid Voices in voice channels: the role badge next to a member, the role
// choice in the member menu and the overview in the voice stage header.

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { clearRaidRoles, setRaidRole } from '../../../api/apps'
import { ConfirmDialog } from '../../../components/Dialog'
import { Icon } from '../../../components/icons'
import { Menu, MenuGroup, MenuItem, MenuRadioItem, MenuSection, MenuSeparator } from '../../../components/Menu'
import { IconButton } from '../../../components/ui'
import { useMenu } from '../../../components/useMenu'
import { apiErrorText } from '../../../i18n'
import { channelVoiceStates, displayName, useRealtime } from '../../../stores/realtime'
import { toast } from '../../../stores/toasts'
import { useAppAllowed } from '../apps'
import { RAID_APP, RAID_ASSIGN, raidRoleName } from './settings'
import { useRaid, useRaidRoleLabel, useRaidSettings } from './store'

const fail = (err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })

/** Icon of a member's raid role in a channel, in the role colour. */
export function RaidRoleBadge({ channelId, userId, size = 14 }: { channelId: string; userId: string; size?: number }) {
  const { t } = useTranslation()
  const label = useRaidRoleLabel(channelId, userId)
  if (!label) return null
  const text = label.role.priority ? t('apps.raid.badgePriority', { role: label.name }) : t('apps.raid.badge', { role: label.name })
  return (
    <span title={text} className="inline-flex shrink-0" style={{ color: label.role.color }} data-raid-role={label.role.key}>
      <Icon name={label.role.icon} size={size} strokeWidth={2.25} />
      <span className="sr-only">{text}</span>
    </span>
  )
}

/**
 * Raid role choice for a member of a voice channel (inside the member's
 * menu). Members with the assign permission pick any role; others may only
 * change their own role, and only to roles without priority.
 */
export function RaidMenuItems({ userId }: { userId: string }) {
  const { t } = useTranslation()
  const settings = useRaidSettings()
  const selfId = useRealtime((s) => s.selfId)
  const channelId = useRealtime((s) => s.voice[userId]?.channel_id ?? null)
  const current = useRaid((s) => (channelId ? s.roles[channelId]?.[userId] : undefined))
  const canAssign = useAppAllowed(RAID_APP, RAID_ASSIGN)
  if (!settings || !channelId) return null
  const self = userId === selfId
  const roles = canAssign ? settings.roles : self && settings.self_assign ? settings.roles.filter((r) => !r.priority) : []
  const canRemove = canAssign || (self && !!current)
  if (roles.length === 0 && !canRemove) return null
  const pick = (role: string | null) => {
    setRaidRole(channelId, userId, role).catch(fail)
  }
  return (
    <>
      <MenuSeparator />
      <MenuGroup label={t('apps.raid.menuTitle')}>
        {roles.map((r) => (
          <MenuRadioItem
            key={r.key}
            label={raidRoleName(r, t)}
            hint={r.priority ? t('apps.raid.priority') : undefined}
            checked={current === r.key}
            onSelect={() => pick(r.key)}
          />
        ))}
        {canRemove && <MenuRadioItem label={t('apps.raid.none')} checked={!current} onSelect={() => pick(null)} />}
      </MenuGroup>
    </>
  )
}

/** Header button of a voice channel: who holds which raid role, and reset. */
export function RaidOverviewButton({ channelId }: { channelId: string }) {
  const { t } = useTranslation()
  const settings = useRaidSettings()
  const assigned = useRaid((s) => s.roles[channelId])
  const voice = useRealtime((s) => s.voice)
  const users = useRealtime((s) => s.users)
  const canAssign = useAppAllowed(RAID_APP, RAID_ASSIGN)
  const menu = useMenu()
  const [confirm, setConfirm] = useState(false)
  if (!settings) return null
  const present = channelVoiceStates(voice, channelId).map((vs) => vs.user_id)
  const holders = (key: string) => present.filter((uid) => assigned?.[uid] === key)
  const count = present.filter((uid) => assigned?.[uid]).length
  return (
    <>
      <IconButton
        icon="crown"
        label={t('apps.raid.overview', { count })}
        tone={count > 0 ? 'active' : 'default'}
        aria-haspopup="menu"
        onClick={(e) => menu.toggleFrom(e.currentTarget)}
      />
      {menu.anchor && (
        <Menu anchor={menu.anchor} onClose={menu.close} label={t('apps.raid.overviewTitle')} width="w-72">
          <MenuSection label={t('apps.raid.overviewTitle')}>
            <ul className="flex flex-col gap-1.5 text-sm">
              {settings.roles.map((r) => {
                const names = holders(r.key).map((uid) => displayName(users[uid]))
                return (
                  <li key={r.key} className="flex items-start gap-2">
                    <span className="mt-0.5" style={{ color: r.color }}>
                      <Icon name={r.icon} size={14} strokeWidth={2.25} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="font-medium text-text">{raidRoleName(r, t)}</span>
                      {r.priority && <span className="ml-1 text-xs text-warning">({t('apps.raid.priority')})</span>}
                      <span className="block truncate text-xs text-muted">{names.length > 0 ? names.join(', ') : t('apps.raid.nobody')}</span>
                    </span>
                  </li>
                )
              })}
            </ul>
            {!canAssign && <p className="mt-2 text-xs text-faint">{t('apps.raid.howToPick')}</p>}
          </MenuSection>
          {canAssign && (
            <>
              <MenuSeparator />
              <MenuItem icon="trash" tone="danger" label={t('apps.raid.clear')} disabled={!assigned} onSelect={() => setConfirm(true)} />
            </>
          )}
        </Menu>
      )}
      {confirm && (
        <ConfirmDialog
          title={t('apps.raid.clearTitle')}
          message={t('apps.raid.clearText')}
          confirmLabel={t('apps.raid.clear')}
          onConfirm={async () => {
            await clearRaidRoles(channelId)
            toast('apps.raid.cleared', 'success')
          }}
          onClose={() => setConfirm(false)}
        />
      )}
    </>
  )
}
