// "Private" switch of the channel dialog: hides a channel or category from
// everyone and lets picked roles and members see it. It edits the same
// overwrites as the permissions tab (everyone: deny VIEW_CHANNEL, picked
// roles and members: allow VIEW_CHANNEL).

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Overwrite } from '../../api/chat'
import type { AdminRole } from '../../api/admin'
import { Permission, hasPermission } from '../../api/permissions'
import type { ChannelKind } from '../../api/types'
import { Checkbox, SelectField, Switch } from '../../components/form'
import { IconButton } from '../../components/ui'
import { roleColor } from '../../lib/format'
import { displayName, memberList, useRealtime } from '../../stores/realtime'
import { allowsView, isPrivateList, setPrivate, setView, targetKey } from './access'

export interface PrivateAccessProps {
  kind: ChannelKind
  value: Overwrite[]
  onChange: (v: Overwrite[]) => void
  /** Roles with their permissions (administrators always see everything). */
  adminRoles?: AdminRole[]
}

export function PrivateAccess({ kind, value, onChange, adminRoles }: PrivateAccessProps) {
  const { t } = useTranslation()
  const roles = useRealtime((s) => s.roles)
  const users = useRealtime((s) => s.users)
  const [adding, setAdding] = useState('')
  const on = isPrivateList(value)
  const isAdminRole = (id: string) => hasPermission(adminRoles?.find((r) => r.id === id)?.permissions ?? 0, Permission.Administrator)
  const sorted = Object.values(roles).sort((a, b) => b.position - a.position)
  const members = value.filter((o) => o.user_id && allowsView(value, targetKey(o)))
  const memberOptions = memberList(users)
    .filter((u) => !u.is_bot && !allowsView(value, `u:${u.id}`))
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
    .slice(0, 300)
    .map((u) => ({ value: u.id, label: displayName(u) }))

  return (
    <section className="flex flex-col gap-3 rounded-md border border-border p-3">
      <Switch
        label={t('channels.private.label')}
        description={t(kind === 'category' ? 'channels.private.categoryHint' : 'channels.private.hint')}
        checked={on}
        onChange={(v) => onChange(setPrivate(value, v))}
      />
      {on && (
        <fieldset className="flex flex-col gap-2">
          <legend className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">{t('channels.private.who')}</legend>
          <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2">
            {sorted.map((r) => {
              const admin = isAdminRole(r.id)
              return (
                <Checkbox
                  key={r.id}
                  label={<span style={{ color: roleColor(r.color) ?? undefined }}>{r.name}</span>}
                  checked={admin || allowsView(value, `r:${r.id}`)}
                  disabled={admin}
                  onChange={(v) => onChange(setView(value, `r:${r.id}`, v))}
                />
              )
            })}
          </div>
          {members.length > 0 && (
            <ul className="flex flex-wrap gap-1.5" aria-label={t('channels.private.members')}>
              {members.map((o) => {
                const name = displayName(users[o.user_id ?? ''])
                return (
                  <li key={o.user_id} className="flex items-center gap-1 rounded-full border border-border bg-surface-2 py-0.5 pr-0.5 pl-2 text-xs">
                    {name}
                    <IconButton icon="close" size="sm" label={t('channels.private.removeMember', { name })} onClick={() => onChange(setView(value, `u:${o.user_id}`, false))} />
                  </li>
                )
              })}
            </ul>
          )}
          <SelectField
            label={t('channels.private.addMember')}
            value={adding}
            onChange={(e) => {
              const id = e.target.value
              setAdding('')
              if (id) onChange(setView(value, `u:${id}`, true))
            }}
            options={[{ value: '', label: t('channels.choose') }, ...memberOptions]}
          />
          <p className="text-xs text-muted">{t('channels.private.admins')}</p>
        </fieldset>
      )}
    </section>
  )
}
