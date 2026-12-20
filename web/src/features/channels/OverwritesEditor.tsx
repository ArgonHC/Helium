// Permission rules of one channel: "everyone", roles and single members get
// allow / inherit / deny per permission. Parent rules are shown next to
// "inherit", and a member check previews the result before saving.

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { InheritedLevel, Overwrite } from '../../api/chat'
import { PERMISSION_NAMES, Permission, bitValue, hasPermission } from '../../api/permissions'
import type { ChannelKind } from '../../api/types'
import { SelectField } from '../../components/form'
import { Icon } from '../../components/icons'
import { Button, IconButton } from '../../components/ui'
import { roleColor } from '../../lib/format'
import { displayName, memberList, useRealtime } from '../../stores/realtime'
import { canView, channelPermissions, subjectOf, choiceOf, inheritedChoice, permissionGroups, targetKey, withChoice, withOverwrite, overwriteFor, type Choice } from './access'

export interface OverwritesEditorProps {
  kind: ChannelKind
  value: Overwrite[]
  onChange: (v: Overwrite[]) => void
  /** Rules of the parents, root first. */
  parents: InheritedLevel[]
  /** The editor's own permissions here: only these bits can be changed. */
  ownPerms: number
  /** Role permissions for the member check (undefined while loading). */
  rolePerms?: Record<string, number>
}

export function OverwritesEditor({ kind, value, onChange, parents, ownPerms, rolePerms }: OverwritesEditorProps) {
  const { t } = useTranslation()
  const roles = useRealtime((s) => s.roles)
  const users = useRealtime((s) => s.users)
  const [selected, setSelected] = useState<string>('everyone')
  const [adding, setAdding] = useState('')

  const label = (key: string) => {
    if (key === 'everyone') return t('channels.everyone')
    const [k, id] = key.split(':', 2)
    return k === 'r' ? (roles[id]?.name ?? t('channels.unknownRole')) : displayName(users[id])
  }
  const targets = ['everyone', ...value.map(targetKey).filter((k) => k !== 'everyone')]
  const used = new Set(targets)
  const roleOptions = Object.values(roles)
    .sort((a, b) => b.position - a.position)
    .filter((r) => !used.has(`r:${r.id}`))
    .map((r) => ({ value: `r:${r.id}`, label: t('channels.roleOption', { name: r.name }) }))
  const userOptions = memberList(users)
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
    .filter((u) => !used.has(`u:${u.id}`))
    .slice(0, 200)
    .map((u) => ({ value: `u:${u.id}`, label: t('channels.userOption', { name: displayName(u) }) }))

  const add = () => {
    if (!adding) return
    onChange(withOverwrite(value, overwriteFor(value, adding)))
    setSelected(adding)
    setAdding('')
  }
  const remove = (key: string) => {
    onChange(value.filter((o) => targetKey(o) !== key))
    if (selected === key) setSelected('everyone')
  }
  const current = overwriteFor(value, selected)
  const update = (next: Overwrite) => onChange(withOverwrite(value, next, targetKey(next) === 'everyone'))
  const hasRules = value.some((o) => o.allow !== 0 || o.deny !== 0)
  const parent = parents.at(-1)

  return (
    <div className="flex flex-col gap-5">
      <div className="flex flex-col gap-4 md:flex-row">
        <div className="flex flex-col gap-2 md:w-56">
          <ul className="flex flex-col gap-0.5" aria-label={t('channels.overwriteTargets')}>
            {targets.map((key) => {
              const role = key.startsWith('r:') ? roles[key.slice(2)] : undefined
              return (
                <li key={key} className="flex items-center gap-1">
                  <button
                    type="button"
                    aria-pressed={selected === key}
                    onClick={() => setSelected(key)}
                    className={`flex flex-1 items-center gap-2 truncate rounded-md px-2 py-1.5 text-left text-sm ${selected === key ? 'bg-surface-3' : 'hover:bg-surface-2'}`}
                  >
                    <Icon name={key === 'everyone' ? 'globe' : key.startsWith('r:') ? 'users' : 'user'} size={14} className="text-faint" />
                    <span className="truncate" style={{ color: roleColor(role?.color) ?? undefined }}>
                      {label(key)}
                    </span>
                  </button>
                  {key !== 'everyone' && <IconButton icon="trash" size="sm" label={t('channels.removeOverwrite', { name: label(key) })} onClick={() => remove(key)} />}
                </li>
              )
            })}
          </ul>
          <SelectField
            label={t('channels.addOverwrite')}
            value={adding}
            onChange={(e) => setAdding(e.target.value)}
            options={[{ value: '', label: t('channels.choose') }, ...roleOptions, ...userOptions]}
          />
          <Button variant="secondary" onClick={add} disabled={!adding}>
            <Icon name="plus" size={16} />
            {t('channels.add')}
          </Button>
          {hasRules && (
            <Button variant="ghost" onClick={() => onChange([])}>
              {parent ? t('channels.syncParent', { name: parent.name }) : t('channels.resetRules')}
            </Button>
          )}
        </div>
        <div className="min-w-0 flex-1">
          {selected === 'everyone' && <p className="mb-2 text-xs text-muted">{t('channels.everyoneHint')}</p>}
          <table className="w-full text-sm" aria-label={t('channels.permissionsFor', { name: label(selected) })}>
            <thead>
              <tr className="text-xs text-muted">
                <th scope="col" className="py-1 text-left font-semibold">
                  {t('channels.permission')}
                </th>
                <th scope="col" className="w-36 py-1 text-right font-semibold">
                  <span className="sr-only">{t('channels.setting')}</span>
                </th>
              </tr>
            </thead>
            {permissionGroups(kind).map((group) => (
              <tbody key={group.id}>
                <tr>
                  <th scope="rowgroup" colSpan={2} className="pt-3 pb-1 text-left text-xs font-semibold tracking-wide text-faint uppercase">
                    {t(`channels.groups.${group.id}`)}
                  </th>
                </tr>
                {group.bits.map((bit) => (
                  <PermissionRow
                    key={bit}
                    bit={bit}
                    choice={choiceOf(current, bit)}
                    inherited={inheritedChoice(parents, selected, bit)}
                    editable={hasPermission(ownPerms, bitValue(bit))}
                    onChange={(c) => update(withChoice(current, bit, c))}
                  />
                ))}
              </tbody>
            ))}
          </table>
        </div>
      </div>
      {rolePerms && <AccessCheck kind={kind} levels={[...parents.map((p) => p.overwrites), value]} rolePerms={rolePerms} />}
    </div>
  )
}

function PermissionRow({
  bit,
  choice,
  inherited,
  editable,
  onChange,
}: {
  bit: number
  choice: Choice
  inherited: { choice: 'allow' | 'deny'; from: string } | null
  editable: boolean
  onChange: (c: Choice) => void
}) {
  const { t } = useTranslation()
  const name = PERMISSION_NAMES[bit]
  return (
    <tr className="border-t border-border">
      <td className="py-1.5 pr-2 align-top">
        <p>{t(`permissions.names.${name}`)}</p>
        <p className="text-xs text-muted">{t(`permissions.descriptions.${name}`)}</p>
        {choice === 'inherit' && inherited && (
          <p className={`mt-0.5 text-xs ${inherited.choice === 'allow' ? 'text-success' : 'text-danger'}`}>
            {t(`channels.inherited.${inherited.choice}`, { name: inherited.from })}
          </p>
        )}
        {!editable && <p className="mt-0.5 text-xs text-faint">{t('channels.notHeld')}</p>}
      </td>
      <td className="py-1.5 align-top">
        <div role="radiogroup" aria-label={t(`permissions.names.${name}`)} className="flex justify-end gap-1">
          {(['deny', 'inherit', 'allow'] as const).map((c) => (
            <label
              key={c}
              title={t(`channels.choice.${c}`)}
              className={`flex h-7 w-9 items-center justify-center rounded border text-xs ${
                choice === c
                  ? c === 'allow'
                    ? 'border-success bg-success/20 text-success'
                    : c === 'deny'
                      ? 'border-danger bg-danger/20 text-danger'
                      : 'border-accent bg-surface-3'
                  : 'border-border text-muted hover:bg-surface-2'
              } ${editable ? 'cursor-pointer' : 'cursor-not-allowed opacity-40'}`}
            >
              <input
                type="radio"
                className="sr-only"
                name={`ow-${bit}`}
                checked={choice === c}
                disabled={!editable}
                onChange={() => onChange(c)}
                aria-label={t(`channels.choice.${c}`)}
              />
              <Icon name={c === 'allow' ? 'check' : c === 'deny' ? 'close' : 'minus'} size={14} />
            </label>
          ))}
        </div>
      </td>
    </tr>
  )
}

/** Shows what one member could do in the channel with the rules being edited. */
function AccessCheck({ kind, levels, rolePerms }: { kind: ChannelKind; levels: Overwrite[][]; rolePerms: Record<string, number> }) {
  const { t } = useTranslation()
  const users = useRealtime((s) => s.users)
  const [userId, setUserId] = useState('')
  const user = userId ? users[userId] : undefined
  const options = memberList(users)
    .filter((u) => !u.is_bot)
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
    .slice(0, 300)
    .map((u) => ({ value: u.id, label: displayName(u) }))
  const subject = user ? subjectOf(user) : null
  const visible = subject ? canView(subject, rolePerms, levels) : false
  const perms = subject && visible ? channelPermissions(subject, rolePerms, levels) : 0
  const bits = permissionGroups(kind).flatMap((g) => g.bits)

  return (
    <section className="rounded-md border border-border p-3" aria-labelledby="access-check-title">
      <h3 id="access-check-title" className="text-sm font-semibold">
        {t('channels.check.title')}
      </h3>
      <p className="mb-2 text-xs text-muted">{t('channels.check.hint')}</p>
      <SelectField
        label={t('channels.check.member')}
        hideLabel
        value={userId}
        onChange={(e) => setUserId(e.target.value)}
        options={[{ value: '', label: t('channels.check.choose') }, ...options]}
      />
      {user && !visible && <p className="mt-2 text-sm text-danger">{t('channels.check.hidden', { name: displayName(user) })}</p>}
      {user && visible && (
        <ul className="mt-2 flex flex-wrap gap-1.5" aria-label={t('channels.check.result', { name: displayName(user) })}>
          {bits.map((bit) => {
            const ok = hasPermission(perms, bitValue(bit))
            return (
              <li
                key={bit}
                className={`flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs ${ok ? 'border-success/50 text-success' : 'border-border text-faint line-through'}`}
              >
                <Icon name={ok ? 'check' : 'close'} size={12} />
                <span>{t(`permissions.names.${PERMISSION_NAMES[bit]}`)}</span>
                <span className="sr-only">{ok ? t('channels.choice.allow') : t('channels.choice.deny')}</span>
              </li>
            )
          })}
          {hasPermission(perms, Permission.Administrator) && <li className="text-xs text-muted">{t('channels.check.admin')}</li>}
        </ul>
      )}
    </section>
  )
}
