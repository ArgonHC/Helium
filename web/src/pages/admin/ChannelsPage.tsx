// Channels: the whole channel tree with each channel's own permission rules
// and, for a picked member, what they can see and do in every channel.
// Editing opens the channel dialog on its permissions tab.

import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { getChannelAccess } from '../../api/admin'
import type { Overwrite } from '../../api/chat'
import { PERMISSION_NAMES, Permission, bitValue, hasPermission } from '../../api/permissions'
import type { ChannelKind, ChannelView } from '../../api/types'
import { SelectField } from '../../components/form'
import { Icon, type IconName } from '../../components/icons'
import { DataTable, type Column } from '../../components/Table'
import { Alert, Button, IconButton } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { channelTree, displayName, memberList, useRealtime, type ChannelNode } from '../../stores/realtime'
import { useUi } from '../../stores/ui'
import { useAdminRoles } from '../../features/admin/useAdminRoles'
import { canView, channelPermissions, subjectOf, targetKey, type AccessSubject } from '../../features/channels/access'
import { AdminPage, SectionGuard } from './AdminLayout'

interface Row {
  channel: ChannelView
  depth: number
  /** Overwrite levels from the root down to this channel. */
  levels: Overwrite[][]
}

function flatten(nodes: ChannelNode[], access: Record<string, Overwrite[]>, depth = 0, parents: Overwrite[][] = []): Row[] {
  return nodes.flatMap((n) => {
    const levels = [...parents, access[n.channel.id] ?? []]
    return [{ channel: n.channel, depth, levels }, ...flatten(n.children, access, depth + 1, levels)]
  })
}

const KIND_ICON: Record<ChannelKind, IconName> = { text: 'hash', voice: 'volume', category: 'list' }

/** The permissions shown per channel kind in the member check. */
const CHECK_BITS: Record<ChannelKind, number[]> = {
  text: [17, 23, 24, 14, 3],
  voice: [17, 18, 19, 21, 22, 3],
  category: [17, 3],
}

export function ChannelsPage() {
  return (
    <SectionGuard section="channels">
      <Channels />
    </SectionGuard>
  )
}

function Channels() {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const roles = useRealtime((s) => s.roles)
  const users = useRealtime((s) => s.users)
  const basePerms = useRealtime((s) => s.permissions)
  const [userId, setUserId] = useState('')
  const access = useQuery({ queryKey: ['admin', 'channel-access'], queryFn: getChannelAccess })
  const { refetch } = access
  // Channel changes (also rules saved by others) arrive as channels.update.
  useEffect(() => {
    void refetch()
  }, [channels, refetch])
  const rolesQuery = useAdminRoles()
  const openModal = useUi((s) => s.openModal)

  const rows = flatten(channelTree(channels), access.data ?? {})
  const rolePerms = rolesQuery.data ? Object.fromEntries(rolesQuery.data.roles.map((r) => [r.id, r.permissions])) : undefined
  const user = userId ? users[userId] : undefined
  const subject: AccessSubject | null = user ? subjectOf(user) : null

  const targetName = (o: Overwrite) => {
    const key = targetKey(o)
    if (key === 'everyone') return t('channels.everyone')
    return o.role_id ? (roles[o.role_id]?.name ?? t('channels.unknownRole')) : displayName(users[o.user_id ?? ''])
  }
  const bitsOf = (mask: number) => PERMISSION_NAMES.flatMap((name, bit) => (mask & bitValue(bit) ? [t(`permissions.names.${name}`)] : []))

  const columns: Column<Row>[] = [
    {
      key: 'name',
      header: t('admin.channels.channel'),
      render: (r) => (
        <span className="flex items-center gap-2" style={{ paddingLeft: `${r.depth * 1.25}rem` }}>
          <Icon name={KIND_ICON[r.channel.kind]} size={16} className="shrink-0 text-faint" />
          <span className={r.channel.kind === 'category' ? 'font-semibold' : ''}>{r.channel.name}</span>
          {r.channel.private && (
            <span className="flex items-center gap-0.5 rounded bg-surface-3 px-1.5 py-0.5 text-[11px] text-muted" title={t('channels.private.badge')}>
              <Icon name="lock" size={11} />
              {t('channels.private.badge')}
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'rules',
      header: t('admin.channels.rules'),
      render: (r) => {
        const own = r.levels.at(-1) ?? []
        if (own.length === 0) return <span className="text-xs text-faint">{r.channel.parent_id ? t('admin.channels.inherits') : t('admin.channels.noRules')}</span>
        return (
          <ul className="flex flex-col gap-0.5 text-xs">
            {own.map((o) => (
              <li key={targetKey(o)}>
                <span className="font-medium">{targetName(o)}:</span>{' '}
                {o.allow !== 0 && <span className="text-success">{bitsOf(o.allow).map((n) => `+${n}`).join(', ')}</span>}
                {o.allow !== 0 && o.deny !== 0 && ' '}
                {o.deny !== 0 && <span className="text-danger">{bitsOf(o.deny).map((n) => `−${n}`).join(', ')}</span>}
              </li>
            ))}
          </ul>
        )
      },
    },
    ...(subject && rolePerms
      ? [
          {
            key: 'access',
            header: t('admin.channels.accessOf', { name: displayName(user) }),
            render: (r: Row) => {
              if (!canView(subject, rolePerms, r.levels)) {
                return (
                  <span className="flex items-center gap-1 text-xs text-danger">
                    <Icon name="eye" size={14} />
                    {t('admin.channels.hidden')}
                  </span>
                )
              }
              const perms = channelPermissions(subject, rolePerms, r.levels)
              return (
                <ul className="flex flex-wrap gap-1" aria-label={t('channels.check.result', { name: displayName(user) })}>
                  {CHECK_BITS[r.channel.kind].map((bit) => {
                    const ok = hasPermission(perms, bitValue(bit))
                    return (
                      <li key={bit} className={`flex items-center gap-0.5 rounded-full border px-1.5 text-[11px] ${ok ? 'border-success/50 text-success' : 'border-border text-faint line-through'}`}>
                        <Icon name={ok ? 'check' : 'close'} size={10} />
                        {t(`permissions.names.${PERMISSION_NAMES[bit]}`)}
                        <span className="sr-only">{ok ? t('channels.choice.allow') : t('channels.choice.deny')}</span>
                      </li>
                    )
                  })}
                </ul>
              )
            },
          },
        ]
      : []),
    {
      key: 'actions',
      header: t('admin.channels.actions'),
      srOnlyHeader: true,
      className: 'w-12',
      render: (r) =>
        hasPermission(r.channel.permissions, Permission.ManageChannels) ? (
          <IconButton
            icon="settings"
            size="sm"
            label={t('admin.channels.editRules', { name: r.channel.name })}
            onClick={() => openModal({ kind: 'editChannel', channelId: r.channel.id, tab: 'permissions' })}
          />
        ) : null,
    },
  ]

  const members = memberList(users)
    .filter((u) => !u.is_bot)
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
    .map((u) => ({ value: u.id, label: displayName(u) }))

  return (
    <AdminPage
      title={t('admin.sections.channels')}
      description={t('admin.channels.description')}
      actions={
        hasPermission(basePerms, Permission.ManageChannels) && (
          <>
            <Button variant="secondary" onClick={() => openModal({ kind: 'createChannel', parentId: null, channelKind: 'category' })}>
              <Icon name="list" size={16} />
              {t('channels.createCategory')}
            </Button>
            <Button onClick={() => openModal({ kind: 'createChannel', parentId: null })}>
              <Icon name="plus" size={16} />
              {t('channels.createChannel')}
            </Button>
          </>
        )
      }
    >
      <div className="max-w-sm">
        <SelectField
          label={t('admin.channels.checkMember')}
          hint={t('admin.channels.checkHint')}
          value={userId}
          onChange={(e) => setUserId(e.target.value)}
          options={[{ value: '', label: t('admin.channels.nobody') }, ...members]}
        />
      </div>
      {access.isError && <Alert>{apiErrorText(access.error)}</Alert>}
      <DataTable
        label={t('admin.sections.channels')}
        rows={rows}
        columns={columns}
        rowKey={(r) => r.channel.id}
        loading={access.isPending}
        empty={t('channels.none')}
        rowClassName={(r) => (r.channel.kind === 'category' ? 'bg-surface-2/50' : '')}
      />
    </AdminPage>
  )
}
