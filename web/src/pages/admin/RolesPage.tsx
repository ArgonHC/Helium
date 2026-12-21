// Role management: list ordered by position, editor with grouped
// permission checkboxes, color, hoist and mention settings.

import { useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { createRole, deleteRole, updateRole, type AdminRole, type RoleInput } from '../../api/admin'
import { isApiError } from '../../api/errors'
import { bitValue, PERMISSION_GROUPS, PERMISSION_NAMES } from '../../api/permissions'
import { ConfirmDialog } from '../../components/Dialog'
import { Checkbox, Section, Switch, TextArea } from '../../components/form'
import { Icon } from '../../components/icons'
import { Alert, Button, Spinner, Tag, TextField } from '../../components/ui'
import { ADMIN_ROLES_KEY, useAdminRoles } from '../../features/admin/useAdminRoles'
import { apiErrorText } from '../../i18n'
import { parseColor, roleColor } from '../../lib/format'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const NEW = 'new'
const ADMINISTRATOR = 1

interface Draft {
  name: string
  description: string
  permissions: number
  position: number
  color: string | null
  hoist: boolean
  mentionable: boolean
}

function draftOf(role: AdminRole | null, nextPosition: number): Draft {
  if (!role) return { name: '', description: '', permissions: 0, position: nextPosition, color: null, hoist: false, mentionable: false }
  return {
    name: role.name,
    description: role.description ?? '',
    permissions: role.permissions,
    position: role.position,
    color: roleColor(role.color),
    hoist: role.hoist,
    mentionable: role.mentionable,
  }
}

function RoleEditor({ role, nextPosition, onSaved, onDeleted }: { role: AdminRole | null; nextPosition: number; onSaved: (r: AdminRole) => void; onDeleted: () => void }) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<Draft>(() => draftOf(role, nextPosition))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const [deleting, setDeleting] = useState(false)
  const admin = (draft.permissions & ADMINISTRATOR) !== 0
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }))
  const toggle = (bit: number, on: boolean) => {
    const v = bitValue(bit)
    set({ permissions: on ? draft.permissions | v : draft.permissions & ~v })
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    const input: RoleInput = {
      name: draft.name.trim(),
      description: draft.description.trim(),
      permissions: draft.permissions,
      position: draft.position,
      hoist: draft.hoist,
      mentionable: draft.mentionable,
    }
    const color = draft.color ? parseColor(draft.color) : null
    if (color !== null) input.color = color
    else if (role) input.clear_color = true
    try {
      const saved = role ? await updateRole(role.id, input) : await createRole(input)
      toast(role ? 'settings.saved' : 'admin.roles.created', 'success', { name: saved.name })
      onSaved(saved)
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const fieldError = (f: string) => (error?.field === f ? error.text : null)
  return (
    <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
      <Section
        title={role ? role.name : t('admin.roles.new')}
        description={role?.system_key ? t('admin.roles.systemHint') : undefined}
        actions={
          role ? (
            <div className="flex items-center gap-2">
              {role.system_key && <Tag tone="accent">{t('admin.roles.system')}</Tag>}
              <Button
                variant="ghost"
                title={t('admin.roles.copyMentionHint')}
                onClick={() => void navigator.clipboard?.writeText(`<@&${role.id}>`).then(() => toast('ui.copied', 'success'))}
              >
                <Icon name="copy" size={16} />
                {t('admin.roles.copyMention')}
              </Button>
            </div>
          ) : undefined
        }
      >
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField label={t('admin.roles.name')} value={draft.name} maxLength={64} error={fieldError('name')} onChange={(e) => set({ name: e.target.value })} />
          <TextField
            label={t('admin.roles.position')}
            type="number"
            min={0}
            max={10000}
            value={draft.position}
            hint={t('admin.roles.positionHint')}
            error={fieldError('position')}
            onChange={(e) => set({ position: Math.max(0, Math.min(10000, Number(e.target.value) || 0)) })}
          />
        </div>
        <TextArea
          label={t('admin.roles.descriptionField')}
          value={draft.description}
          maxLength={256}
          rows={2}
          error={fieldError('description')}
          onChange={(e) => set({ description: e.target.value })}
        />
        <div className="flex flex-wrap items-end gap-3">
          <label className="flex flex-col gap-1.5">
            <span className="text-xs font-semibold tracking-wide text-muted uppercase">{t('admin.roles.color')}</span>
            <input
              type="color"
              value={draft.color ?? '#99aab5'}
              onChange={(e) => set({ color: e.target.value })}
              className="h-9 w-16 cursor-pointer rounded border border-border bg-surface-2"
            />
          </label>
          {draft.color && (
            <Button variant="ghost" onClick={() => set({ color: null })}>
              {t('admin.roles.noColor')}
            </Button>
          )}
          <span className="pb-2 text-sm font-medium" style={draft.color ? { color: draft.color } : undefined}>
            {draft.name || t('admin.roles.preview')}
          </span>
        </div>
        <Switch label={t('admin.roles.hoist')} description={t('admin.roles.hoistHint')} checked={draft.hoist} onChange={(v) => set({ hoist: v })} />
        <Switch label={t('admin.roles.mentionable')} description={t('admin.roles.mentionableHint')} checked={draft.mentionable} onChange={(v) => set({ mentionable: v })} />
      </Section>
      <Section title={t('admin.roles.permissions')} description={t('admin.roles.permissionsHint')}>
        {admin && <Alert tone="warning">{t('admin.roles.adminWarning')}</Alert>}
        {fieldError('permissions') && <Alert>{fieldError('permissions')}</Alert>}
        {PERMISSION_GROUPS.map((g) => (
          <fieldset key={g.id} className="flex flex-col gap-2">
            <legend className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">{t(`admin.roles.groups.${g.id}`)}</legend>
            <div className="grid gap-x-6 gap-y-2 sm:grid-cols-2">
              {g.bits.map((bit) => {
                const name = PERMISSION_NAMES[bit]
                const on = (draft.permissions & bitValue(bit)) !== 0
                return (
                  <Checkbox
                    key={bit}
                    checked={on || (admin && bit !== 0)}
                    disabled={admin && bit !== 0}
                    onChange={(v) => toggle(bit, v)}
                    label={t(`permissions.names.${name}`)}
                    description={t(`permissions.descriptions.${name}`)}
                  />
                )
              })}
            </div>
          </fieldset>
        ))}
      </Section>
      {error && !error.field && <Alert>{error.text}</Alert>}
      <div className="flex flex-wrap justify-between gap-2">
        {role && !role.system_key ? (
          <Button variant="ghost" className="text-danger" onClick={() => setDeleting(true)}>
            <Icon name="trash" size={16} />
            {t('admin.roles.delete')}
          </Button>
        ) : (
          <span />
        )}
        <Button type="submit" busy={busy} disabled={!draft.name.trim()}>
          {role ? t('ui.save') : t('admin.roles.create')}
        </Button>
      </div>
      {deleting && role && (
        <ConfirmDialog
          title={t('admin.roles.deleteTitle', { name: role.name })}
          message={t('admin.roles.deleteText')}
          confirmLabel={t('ui.delete')}
          onClose={() => setDeleting(false)}
          onConfirm={async () => {
            await deleteRole(role.id)
            toast('admin.roles.deleted', 'success', { name: role.name })
            onDeleted()
          }}
        />
      )}
    </form>
  )
}

export function RolesPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const roles = useAdminRoles()
  const [selected, setSelected] = useState<string | null>(null)
  const list = [...(roles.data?.roles ?? [])].sort((a, b) => b.position - a.position)
  const current = selected === NEW ? null : (list.find((r) => r.id === selected) ?? list[0] ?? null)
  const editing = selected === NEW ? NEW : (current?.id ?? null)
  // A new role starts just above the lowest custom roles, below the system ones.
  const nextPosition = Math.max(1, ...list.filter((r) => !r.system_key).map((r) => r.position + 1))

  const refresh = async (focus: string | null) => {
    await qc.invalidateQueries({ queryKey: ADMIN_ROLES_KEY })
    setSelected(focus)
  }

  return (
    <SectionGuard section="roles">
      <AdminPage
        title={t('admin.sections.roles')}
        description={t('admin.roles.description')}
        actions={
          <Button onClick={() => setSelected(NEW)}>
            <Icon name="plus" size={16} />
            {t('admin.roles.create')}
          </Button>
        }
      >
        {roles.isLoading && (
          <div className="flex justify-center py-8">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {roles.isError && <Alert>{apiErrorText(roles.error)}</Alert>}
        {roles.data && (
          <div className="grid gap-4 lg:grid-cols-[16rem_1fr]">
            <nav aria-label={t('admin.roles.list')}>
              <ul className="flex flex-col gap-0.5 rounded-lg border border-border bg-surface p-1">
                {list.map((r) => (
                  <li key={r.id}>
                    <button
                      type="button"
                      aria-current={editing === r.id ? 'true' : undefined}
                      onClick={() => setSelected(r.id)}
                      className={`flex w-full items-center gap-2 rounded-md px-3 py-2 text-left text-sm ${editing === r.id ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`}
                    >
                      <span aria-hidden="true" className="h-2.5 w-2.5 shrink-0 rounded-full bg-faint" style={r.color !== null ? { background: roleColor(r.color) ?? undefined } : undefined} />
                      <span className="min-w-0 flex-1 truncate">{r.name}</span>
                      {r.system_key && <Icon name="lock" size={14} className="text-faint" />}
                      <span className="text-xs text-faint tabular-nums">{r.position}</span>
                    </button>
                  </li>
                ))}
                {selected === NEW && (
                  <li>
                    <span className="flex items-center gap-2 rounded-md bg-surface-3 px-3 py-2 text-sm">
                      <Icon name="plus" size={14} />
                      {t('admin.roles.new')}
                    </span>
                  </li>
                )}
              </ul>
            </nav>
            {(current || selected === NEW) && (
              <RoleEditor
                key={editing ?? NEW}
                role={current}
                nextPosition={nextPosition}
                onSaved={(r) => void refresh(r.id)}
                onDeleted={() => void refresh(null)}
              />
            )}
          </div>
        )}
      </AdminPage>
    </SectionGuard>
  )
}
