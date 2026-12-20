// Member list: everyone on the server, online and offline, with rank,
// presence, status message and voice channel. It sits at the right edge of
// every page on large screens (avatars only between lg and xl, or always when
// the user prefers it) and opens over the content on smaller screens.

import { useEffect, useMemo, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import { Permission, hasPermission } from '../../api/permissions'
import type { RoleView, UserView } from '../../api/types'
import { Icon } from '../../components/icons'
import { BotTag, IconButton } from '../../components/ui'
import { HomeServerTag } from '../federation/HomeServerTag'
import { useMenu } from '../../components/useMenu'
import { formatDateTime, roleColor } from '../../lib/format'
import { displayName, memberList, timeoutEnd, useRealtime } from '../../stores/realtime'
import { useUi } from '../../stores/ui'
import { colorRole, filterMembers, groupMembers, topRole } from './members'
import { UserAvatar } from './UserAvatar'
import { UserMenu } from './UserMenu'

/** Responsive classes: `full` parts show names, `rail` parts only the avatar layout. */
interface Layout {
  width: string
  full: string
  rail: string
  row: string
  toggle: string
  railIcon: string
}

const LAYOUTS: Record<'auto' | 'compact', Layout> = {
  auto: {
    width: 'lg:w-16 xl:w-64',
    full: 'lg:max-xl:hidden',
    rail: 'hidden lg:max-xl:block',
    row: 'lg:max-xl:justify-center lg:max-xl:px-0',
    toggle: 'max-xl:hidden',
    railIcon: 'hidden lg:max-xl:block',
  },
  compact: {
    width: 'lg:w-16',
    full: 'lg:hidden',
    rail: 'hidden lg:block',
    row: 'lg:justify-center lg:px-0',
    toggle: 'max-lg:hidden lg:mx-auto',
    railIcon: 'hidden',
  },
}

export function MemberList() {
  const { t } = useTranslation()
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const open = useUi((s) => s.membersOpen)
  const compact = useUi((s) => s.membersCompact)
  const layout = LAYOUTS[compact ? 'compact' : 'auto']
  const [query, setQuery] = useState('')
  const list = useMemo(() => memberList(users), [users])
  const filtered = useMemo(() => filterMembers(list, roles, query), [list, roles, query])
  const groups = useMemo(() => groupMembers(filtered, roles, t('members.online'), t('members.offline')), [filtered, roles, t])
  const online = list.filter((u) => u.presence !== 'offline').length
  const close = () => useUi.getState().setMembersOpen(false)

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') useUi.getState().setMembersOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open])

  return (
    <>
      {open && <button type="button" aria-label={t('members.close')} className="fixed inset-0 z-20 bg-black/50 lg:hidden" onClick={close} />}
      <aside
        aria-label={t('members.title')}
        className={`fixed inset-y-0 right-0 z-30 w-72 pt-[env(safe-area-inset-top)] pr-[env(safe-area-inset-right)] pb-[env(safe-area-inset-bottom)] lg:p-0 max-w-[85vw] shrink-0 flex-col border-l border-border bg-surface shadow-xl lg:static lg:z-auto lg:flex lg:max-w-none lg:shadow-none ${open ? 'flex' : 'hidden'} ${layout.width}`}
      >
        <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border px-3">
          <h2 className={`min-w-0 flex-1 truncate text-sm font-semibold ${layout.full}`}>{t('members.title')}</h2>
          <span className={`shrink-0 text-xs text-muted ${layout.full}`}>{t('members.summary', { online, total: list.length })}</span>
          <span className={`mx-auto text-faint ${layout.railIcon}`} title={t('members.summary', { online, total: list.length })}>
            <Icon name="users" />
          </span>
          <IconButton
            size="sm"
            icon={compact ? 'chevronLeft' : 'chevronRight'}
            label={compact ? t('members.expand') : t('members.compact')}
            className={layout.toggle}
            onClick={() => useUi.getState().setMembersCompact(!compact)}
          />
          <IconButton size="sm" icon="close" label={t('members.close')} className="lg:hidden" onClick={close} />
        </header>
        <div className={`shrink-0 px-3 pt-3 ${layout.full}`}>
          <label className="flex items-center gap-2 rounded-md border border-border bg-surface-2 px-2 focus-within:border-accent">
            <Icon name="search" size={14} className="text-faint" />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape' && query) {
                  e.preventDefault()
                  e.stopPropagation()
                  setQuery('')
                }
              }}
              aria-label={t('members.search')}
              placeholder={t('members.search')}
              className="h-8 min-w-0 flex-1 bg-transparent text-sm outline-none placeholder:text-faint"
            />
          </label>
        </div>
        <div className="flex-1 overflow-x-hidden overflow-y-auto px-2 py-3">
          {groups.length === 0 && <p className={`px-2 py-4 text-center text-sm text-muted ${layout.full}`}>{t('members.noMatch')}</p>}
          {groups.map((g, i) => (
            <section key={g.id} aria-label={t('members.group', { name: g.label, count: g.members.length })} className="mb-4">
              <h3 className={`mb-1 truncate px-2 text-xs font-semibold tracking-wide text-faint uppercase ${layout.full}`}>
                {g.label} — {g.members.length}
              </h3>
              {i > 0 && <hr className={`mx-auto mb-3 w-8 border-border ${layout.rail}`} />}
              <ul className="flex flex-col gap-0.5">
                {g.members.map((u) => (
                  <Member key={u.id} user={u} roles={roles} layout={layout} />
                ))}
              </ul>
            </section>
          ))}
        </div>
      </aside>
    </>
  )
}

/** Tinted badge in the role color, or neutral for roles without one. */
function rankStyle(color: string | null): CSSProperties | undefined {
  if (!color) return undefined
  return { color, background: `color-mix(in srgb, ${color} 16%, transparent)` }
}

function Member({ user, roles, layout }: { user: UserView; roles: Record<string, RoleView>; layout: Layout }) {
  const { t, i18n } = useTranslation()
  const menu = useMenu()
  const [row, setRow] = useState<HTMLButtonElement | null>(null)
  // Only moderators see who is timed out.
  const canModerate = useRealtime((s) => hasPermission(s.permissions, Permission.MuteMembers))
  const timeout = canModerate ? timeoutEnd(user) : null
  const timeoutText = timeout ? t('members.timedOut', { until: formatDateTime(timeout.toISOString(), i18n.language) }) : null
  const voiceChannel = useRealtime((s) => {
    const vs = s.voice[user.id]
    return vs ? s.channels[vs.channel_id]?.name : undefined
  })
  const name = displayName(user)
  const rank = topRole(user, roles)
  const nameColor = roleColor(colorRole(user, roles)?.color)
  const presence = t(`presence.state.${user.presence}`)
  const inVoice = voiceChannel ? t('members.inVoice', { channel: voiceChannel }) : null
  const details = [name, rank?.name, presence, user.status_text, inVoice, timeoutText].filter(Boolean).join(' · ')
  return (
    <li>
      <button
        ref={setRow}
        type="button"
        onClick={(e) => menu.toggleFrom(e.currentTarget)}
        onContextMenu={menu.openAt}
        aria-label={t('users.actionsFor', { name })}
        aria-haspopup="menu"
        title={details}
        className={`flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left hover:bg-surface-2 ${layout.row} ${user.presence === 'offline' ? 'opacity-60' : ''}`}
      >
        <UserAvatar name={name} url={user.avatar_url} size={32} presence={user.presence} />
        <span className={`min-w-0 flex-1 ${layout.full}`}>
          <span className="flex items-center gap-1.5">
            <span className="truncate text-sm font-medium" style={{ color: nameColor ?? undefined }}>
              {name}
            </span>
            {user.is_bot && <BotTag />}
            {user.home_server_id && <HomeServerTag serverId={user.home_server_id} compact />}
            {inVoice && <Icon name="volume" size={14} className="text-success" />}
            {timeoutText && (
              <span className="text-warning" role="img" aria-label={timeoutText}>
                <Icon name="hourglass" size={13} />
              </span>
            )}
          </span>
          <span className="mt-0.5 flex items-center gap-1.5 text-xs text-muted">
            {rank && (
              <span
                className={`max-w-[60%] shrink-0 truncate rounded px-1.5 py-px text-[10px] leading-4 font-semibold tracking-wide uppercase ${rank.color === null ? 'bg-surface-3 text-muted' : ''}`}
                style={rankStyle(roleColor(rank.color))}
              >
                {rank.name}
              </span>
            )}
            <span className="truncate">{user.status_text || presence}</span>
          </span>
        </span>
      </button>
      {menu.anchor && <UserMenu userId={user.id} anchor={menu.anchor} onClose={menu.close} ignore={row} />}
    </li>
  )
}
