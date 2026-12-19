// Admin settings of Raid Voices: the raid roles (name, icon, colour,
// priority, order), ducking strength and self assignment.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Section, Slider, Switch } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Menu, MenuRadioItem } from '../../../components/Menu'
import { Alert, Button, IconButton, TextField } from '../../../components/ui'
import { useMenu } from '../../../components/useMenu'
import {
  isBuiltinRole,
  MAX_DUCKING_DB,
  MAX_RAID_NAME,
  MAX_RAID_ROLES,
  MIN_DUCKING_DB,
  parseRaidSettings,
  RAID_ICONS,
  raidRoleName,
  roleKeyFromName,
  validateRaidSettings,
  type RaidIcon,
  type RaidRole,
  type RaidSettings,
} from './settings'

function IconPicker({ value, color, label, onChange }: { value: RaidIcon; color: string; label: string; onChange: (icon: RaidIcon) => void }) {
  const { t } = useTranslation()
  const menu = useMenu()
  return (
    <>
      <button
        type="button"
        aria-haspopup="menu"
        aria-label={label}
        title={label}
        onClick={(e) => menu.toggleFrom(e.currentTarget)}
        className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md border border-border bg-surface-2 hover:border-accent"
        style={{ color }}
      >
        <Icon name={value} size={18} strokeWidth={2.25} />
      </button>
      {menu.anchor && (
        <Menu anchor={menu.anchor} onClose={menu.close} label={label}>
          {RAID_ICONS.map((icon) => (
            <MenuRadioItem key={icon} label={t(`apps.raid.icons.${icon}`)} checked={icon === value} onSelect={() => onChange(icon)} />
          ))}
        </Menu>
      )}
    </>
  )
}

const ROW = 'grid grid-cols-[3.5rem_minmax(7rem,1fr)_3.5rem_5.5rem_6rem] items-center gap-3'

function RoleRow({
  role,
  index,
  count,
  onChange,
  onMove,
  onRemove,
}: {
  role: RaidRole
  index: number
  count: number
  onChange: (role: RaidRole) => void
  onMove: (delta: number) => void
  onRemove: () => void
}) {
  const { t } = useTranslation()
  const shown = raidRoleName(role, t)
  const builtin = isBuiltinRole(role.key)
  return (
    <li className={`${ROW} rounded-md border border-border bg-surface-2 px-3 py-2`}>
      <IconPicker
        value={role.icon}
        color={role.color}
        label={t('apps.raid.settings.iconOf', { role: shown })}
        onChange={(icon) => onChange({ ...role, icon })}
      />
      <input
        value={role.name}
        maxLength={MAX_RAID_NAME}
        aria-label={t('apps.raid.settings.nameOf', { role: shown })}
        placeholder={builtin ? t(`apps.raid.roles.${role.key}`) : undefined}
        onChange={(e) => onChange({ ...role, name: e.target.value })}
        className="min-w-0 rounded-md border border-border bg-surface px-3 py-2 text-sm text-text placeholder:text-faint focus:border-accent focus:outline-none"
      />
      <input
        type="color"
        value={role.color}
        aria-label={t('apps.raid.settings.colorOf', { role: shown })}
        onChange={(e) => onChange({ ...role, color: e.target.value })}
        className="h-9 w-12 cursor-pointer rounded-md border border-border bg-surface p-1"
      />
      <Switch
        hideLabel
        label={t('apps.raid.settings.priorityOf', { role: shown })}
        checked={role.priority}
        onChange={(priority) => onChange({ ...role, priority })}
      />
      <div className="flex gap-1">
        <IconButton icon="arrowUp" size="sm" label={t('apps.raid.settings.moveUp', { role: shown })} disabled={index === 0} onClick={() => onMove(-1)} />
        <IconButton
          icon="arrowDown"
          size="sm"
          label={t('apps.raid.settings.moveDown', { role: shown })}
          disabled={index === count - 1}
          onClick={() => onMove(1)}
        />
        <IconButton icon="trash" size="sm" label={t('apps.raid.settings.remove', { role: shown })} disabled={count <= 1} onClick={onRemove} />
      </div>
    </li>
  )
}

/** Props of every app settings form (see pages/admin/AppsPage). */
export interface AppSettingsFormProps {
  settings: unknown
  onSave: (settings: unknown) => Promise<void>
}

export function RaidSettingsForm({ settings, onSave }: AppSettingsFormProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<RaidSettings>(() => parseRaidSettings(settings))
  const [newName, setNewName] = useState('')
  const [busy, setBusy] = useState(false)
  const problem = validateRaidSettings(draft)

  const setRole = (i: number, role: RaidRole) => setDraft((d) => ({ ...d, roles: d.roles.map((r, j) => (j === i ? role : r)) }))
  const move = (i: number, delta: number) =>
    setDraft((d) => {
      const roles = [...d.roles]
      const [r] = roles.splice(i, 1)
      roles.splice(i + delta, 0, r)
      return { ...d, roles }
    })
  const remove = (i: number) => setDraft((d) => ({ ...d, roles: d.roles.filter((_, j) => j !== i) }))
  const add = (e: FormEvent) => {
    e.preventDefault()
    const name = newName.trim()
    if (!name || draft.roles.length >= MAX_RAID_ROLES) return
    const key = roleKeyFromName(
      name,
      draft.roles.map((r) => r.key),
    )
    setDraft((d) => ({ ...d, roles: [...d.roles, { key, name, icon: 'flag', color: '#5b8def', priority: false }] }))
    setNewName('')
  }

  const save = async () => {
    if (problem) return
    setBusy(true)
    try {
      await onSave({ ...draft, roles: draft.roles.map((r) => ({ ...r, name: r.name.trim() })) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Section title={t('apps.raid.settings.roles')} description={t('apps.raid.settings.rolesHint')}>
        <div className={`${ROW} px-3 text-xs font-semibold tracking-wide text-muted uppercase`} aria-hidden="true">
          <span>{t('apps.raid.settings.icon')}</span>
          <span>{t('apps.raid.settings.name')}</span>
          <span>{t('apps.raid.settings.color')}</span>
          <span>{t('apps.raid.settings.priority')}</span>
          <span />
        </div>
        <ul className="-mt-2 flex flex-col gap-2">
          {draft.roles.map((r, i) => (
            <RoleRow
              key={r.key}
              role={r}
              index={i}
              count={draft.roles.length}
              onChange={(role) => setRole(i, role)}
              onMove={(d) => move(i, d)}
              onRemove={() => remove(i)}
            />
          ))}
        </ul>
        <form onSubmit={add} className="flex flex-wrap items-end gap-3">
          <TextField
            className="min-w-48 flex-1"
            label={t('apps.raid.settings.newRole')}
            value={newName}
            maxLength={MAX_RAID_NAME}
            disabled={draft.roles.length >= MAX_RAID_ROLES}
            hint={draft.roles.length >= MAX_RAID_ROLES ? t('apps.raid.settings.full', { max: MAX_RAID_ROLES }) : undefined}
            onChange={(e) => setNewName(e.target.value)}
          />
          <Button type="submit" variant="secondary" disabled={!newName.trim() || draft.roles.length >= MAX_RAID_ROLES}>
            <Icon name="plus" size={16} />
            {t('apps.raid.settings.addRole')}
          </Button>
        </form>
      </Section>
      <Section title={t('apps.raid.settings.voice')}>
        <Slider
          label={t('apps.raid.settings.ducking')}
          hint={t('apps.raid.settings.duckingHint')}
          min={MIN_DUCKING_DB}
          max={MAX_DUCKING_DB}
          step={1}
          value={draft.ducking_db}
          display={`−${draft.ducking_db} dB`}
          onChange={(v) => setDraft((d) => ({ ...d, ducking_db: v }))}
        />
        <Switch
          label={t('apps.raid.settings.selfAssign')}
          description={t('apps.raid.settings.selfAssignHint')}
          checked={draft.self_assign}
          onChange={(self_assign) => setDraft((d) => ({ ...d, self_assign }))}
        />
      </Section>
      {problem && <Alert tone="warning">{t(`apps.raid.settings.errors.${problem}`)}</Alert>}
      <div className="flex justify-end">
        <Button onClick={() => void save()} busy={busy} disabled={!!problem}>
          {t('admin.apps.saveSettings')}
        </Button>
      </div>
    </>
  )
}
