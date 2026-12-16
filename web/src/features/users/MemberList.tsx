// Member list grouped by hoisted roles, then online and offline members.

import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { RoleView, UserView } from '../../api/types'
import { useMenu } from '../../components/useMenu'
import { roleColor } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { groupMembers } from './members'
import { UserAvatar } from './UserAvatar'
import { UserMenu } from './UserMenu'

export function MemberList() {
  const { t } = useTranslation()
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const groups = useMemo(() => groupMembers(Object.values(users), roles, t('members.online'), t('members.offline')), [users, roles, t])
  return (
    <aside aria-label={t('members.title')} className="hidden w-60 shrink-0 flex-col overflow-y-auto border-l border-border bg-surface px-2 py-3 lg:flex">
      {groups.map((g) => (
        <section key={g.id} aria-label={t('members.group', { name: g.label, count: g.members.length })} className="mb-4">
          <h2 className="mb-1 px-2 text-xs font-semibold tracking-wide text-faint uppercase">
            {g.label} — {g.members.length}
          </h2>
          <ul className="flex flex-col gap-0.5">
            {g.members.map((u) => (
              <Member key={u.id} user={u} roles={roles} />
            ))}
          </ul>
        </section>
      ))}
    </aside>
  )
}

function Member({ user, roles }: { user: UserView; roles: Record<string, RoleView> }) {
  const { t } = useTranslation()
  const menu = useMenu()
  const [row, setRow] = useState<HTMLButtonElement | null>(null)
  const top = user.role_ids
    .map((id) => roles[id])
    .filter((r): r is RoleView => !!r && r.color !== null)
    .sort((a, b) => b.position - a.position)[0]
  const name = displayName(user)
  return (
    <li>
      <button
        ref={setRow}
        type="button"
        onClick={(e) => menu.toggleFrom(e.currentTarget)}
        onContextMenu={menu.openAt}
        aria-label={t('users.actionsFor', { name })}
        aria-haspopup="menu"
        className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left hover:bg-surface-2 ${user.presence === 'offline' ? 'opacity-50' : ''}`}
      >
        <UserAvatar name={name} url={user.avatar_url} size={32} presence={user.presence} />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm" style={{ color: roleColor(top?.color) ?? undefined }}>
            {name}
          </span>
          {user.status_text && <span className="block truncate text-xs text-muted">{user.status_text}</span>}
        </span>
      </button>
      {menu.anchor && <UserMenu userId={user.id} anchor={menu.anchor} onClose={menu.close} ignore={row} />}
    </li>
  )
}
