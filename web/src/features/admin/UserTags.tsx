// Status and role labels for accounts in the admin dashboard.

import { useTranslation } from 'react-i18next'
import type { AdminRole, AdminUser } from '../../api/admin'
import { Tag } from '../../components/ui'
import { roleColor } from '../../lib/format'

export function StatusTag({ user }: { user: Pick<AdminUser, 'account_status' | 'locked_until'> }) {
  const { t } = useTranslation()
  const tone = user.account_status === 'active' ? 'success' : user.account_status === 'pending_approval' ? 'warning' : 'danger'
  return (
    <span className="inline-flex flex-wrap gap-1">
      <Tag tone={tone}>{t(`admin.users.status.${user.account_status}`)}</Tag>
      {user.locked_until && <Tag tone="warning">{t('admin.users.locked')}</Tag>}
    </span>
  )
}

export function RoleTags({ ids, roles }: { ids: string[]; roles: AdminRole[] }) {
  const byId = new Map(roles.map((r) => [r.id, r]))
  const list = ids
    .map((id) => byId.get(id))
    .filter((r): r is AdminRole => r !== undefined)
    .sort((a, b) => b.position - a.position)
  return (
    <span className="inline-flex flex-wrap gap-1">
      {list.map((r) => (
        <Tag key={r.id} color={roleColor(r.color)}>
          {r.name}
        </Tag>
      ))}
    </span>
  )
}
