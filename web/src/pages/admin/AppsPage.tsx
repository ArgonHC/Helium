// Apps: the catalog of optional apps bundled with Helium. Administrators
// install, enable, disable and uninstall them, grant their permissions to
// roles and change their settings (/admin/apps/:id).

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams } from 'react-router'
import { installApp, listAdminApps, uninstallApp, updateApp, type AdminApp, type AdminApps, type GrantableRole } from '../../api/apps'
import { ConfirmDialog } from '../../components/Dialog'
import { Checkbox, Section, Switch } from '../../components/form'
import { Icon } from '../../components/icons'
import { Alert, Button, EmptyState, Spinner, Tag } from '../../components/ui'
import { appIcon } from '../../features/apps/apps'
import { RaidSettingsForm, type AppSettingsFormProps } from '../../features/apps/raid/RaidSettingsForm'
import { PnpSettingsForm } from '../../features/apps/pnp/PnpSettingsForm'
import { PodcasterSettingsForm } from '../../features/apps/podcaster/PodcasterSettingsForm'
import { SoundboardSettingsForm } from '../../features/apps/soundboard/SoundboardSettingsForm'
import { WoWSettingsForm } from '../../features/apps/wow/WoWSettingsForm'
import { apiErrorText } from '../../i18n'
import { formatDateTime, roleColor } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const ADMIN_APPS_KEY = ['admin', 'apps'] as const

/** Settings forms of the apps, by app id. */
const SETTINGS_FORMS: Record<string, ComponentType<AppSettingsFormProps>> = {
  'raid-voices': RaidSettingsForm,
  'wow-forever': WoWSettingsForm,
  soundboard: SoundboardSettingsForm,
  podcaster: PodcasterSettingsForm,
  'pen-and-paper': PnpSettingsForm,
}

function useAdminApps() {
  return useQuery({ queryKey: ADMIN_APPS_KEY, queryFn: listAdminApps })
}

const fail = (err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })

function StatusTag({ app }: { app: AdminApp }) {
  const { t } = useTranslation()
  if (!app.installed) return <Tag>{t('admin.apps.notInstalled')}</Tag>
  return app.enabled ? <Tag tone="success">{t('admin.apps.enabled')}</Tag> : <Tag tone="warning">{t('admin.apps.disabled')}</Tag>
}

function AppCard({ app }: { app: AdminApp }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const name = t(`apps.${app.id}.name`)
  const run = async (fn: () => Promise<unknown>, done: string) => {
    setBusy(true)
    try {
      await fn()
      toast(done, 'success', { name })
      await qc.invalidateQueries({ queryKey: ADMIN_APPS_KEY })
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <li className="flex flex-col gap-3 rounded-lg border border-border bg-surface p-4">
      <div className="flex items-start gap-3">
        <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg bg-accent/15 text-accent">
          <Icon name={appIcon(app.id)} size={22} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="font-semibold">{name}</h3>
            <StatusTag app={app} />
          </div>
          <p className="text-xs text-muted">{t('admin.apps.version', { version: app.version })}</p>
        </div>
      </div>
      <p className="flex-1 text-sm text-muted">{t(`apps.${app.id}.description`)}</p>
      <div className="flex flex-wrap items-center gap-2">
        {app.installed ? (
          <>
            <Link
              to={`/admin/apps/${encodeURIComponent(app.id)}`}
              className="inline-flex items-center gap-2 rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent-strong"
            >
              <Icon name="sliders" size={16} />
              {t('admin.apps.configure')}
            </Link>
            <Button
              variant="secondary"
              busy={busy}
              onClick={() => void run(() => updateApp(app.id, { enabled: !app.enabled }), app.enabled ? 'admin.apps.disabledToast' : 'admin.apps.enabledToast')}
            >
              {app.enabled ? t('admin.apps.disable') : t('admin.apps.enable')}
            </Button>
          </>
        ) : (
          <Button busy={busy} onClick={() => void run(() => installApp(app.id), 'admin.apps.installedToast')}>
            <Icon name="download" size={16} />
            {t('admin.apps.install')}
          </Button>
        )}
      </div>
    </li>
  )
}

export function AppsPage() {
  const { t } = useTranslation()
  const apps = useAdminApps()
  return (
    <SectionGuard section="apps">
      <AdminPage title={t('admin.sections.apps')} description={t('admin.apps.description')}>
        {apps.isPending ? (
          <Spinner label={t('app.loading')} />
        ) : apps.isError ? (
          <Alert>{apiErrorText(apps.error)}</Alert>
        ) : apps.data.apps.length === 0 ? (
          <EmptyState icon="puzzle" title={t('admin.apps.empty')} />
        ) : (
          <ul className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
            {apps.data.apps.map((app) => (
              <AppCard key={app.id} app={app} />
            ))}
          </ul>
        )}
      </AdminPage>
    </SectionGuard>
  )
}

/** Checkbox list of the roles an app permission can be granted to. */
function GrantPicker({ label, roles, value, onChange }: { label: string; roles: GrantableRole[]; value: string[]; onChange: (ids: string[]) => void }) {
  const sorted = [...roles].sort((a, b) => b.position - a.position)
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">{label}</legend>
      {sorted.map((r) => {
        const color = roleColor(r.color)
        return (
          <Checkbox
            key={r.id}
            checked={value.includes(r.id)}
            onChange={(on) => onChange(on ? [...value, r.id] : value.filter((x) => x !== r.id))}
            label={
              <span className="inline-flex items-center gap-2">
                <span aria-hidden="true" className="h-2.5 w-2.5 rounded-full bg-faint" style={color ? { background: color } : undefined} />
                {r.name}
              </span>
            }
          />
        )
      })}
    </fieldset>
  )
}

function Permissions({ app, roles }: { app: AdminApp; roles: GrantableRole[] }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [draft, setDraft] = useState(app.grants)
  const [busy, setBusy] = useState(false)
  const changed = JSON.stringify(draft) !== JSON.stringify(app.grants)
  if (app.permissions.length === 0) return null
  const save = async () => {
    setBusy(true)
    try {
      const updated = await updateApp(app.id, { grants: draft })
      qc.setQueryData<AdminApps>(ADMIN_APPS_KEY, (data) => data && { ...data, apps: data.apps.map((a) => (a.id === updated.id ? updated : a)) })
      toast('admin.apps.saved', 'success')
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Section
      title={t('admin.apps.permissions')}
      description={t('admin.apps.permissionsHint')}
      actions={
        <Button onClick={() => void save()} busy={busy} disabled={!changed}>
          {t('ui.save')}
        </Button>
      }
    >
      <div className="grid gap-6 md:grid-cols-2">
        {app.permissions.map((p) => (
          <div key={p.key} className="flex flex-col gap-2">
            <GrantPicker
              label={t(`apps.${app.id}.permissionNames.${p.key}`)}
              roles={roles}
              value={draft[p.key] ?? []}
              onChange={(ids) => setDraft((d) => ({ ...d, [p.key]: ids }))}
            />
            <p className="text-xs text-muted">{t(`apps.${app.id}.permissions.${p.key}`)}</p>
          </div>
        ))}
      </div>
    </Section>
  )
}

function AppDetail({ app, roles }: { app: AdminApp; roles: GrantableRole[] }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const users = useRealtime((s) => s.users)
  const [busy, setBusy] = useState(false)
  const [uninstalling, setUninstalling] = useState(false)
  const name = t(`apps.${app.id}.name`)
  const SettingsForm = SETTINGS_FORMS[app.id]
  const replace = (updated: AdminApp) =>
    qc.setQueryData<AdminApps>(ADMIN_APPS_KEY, (data) => data && { ...data, apps: data.apps.map((a) => (a.id === updated.id ? updated : a)) })

  const toggle = async (enabled: boolean) => {
    setBusy(true)
    try {
      replace(await updateApp(app.id, { enabled }))
      toast(enabled ? 'admin.apps.enabledToast' : 'admin.apps.disabledToast', 'success', { name })
    } catch (err) {
      fail(err)
    } finally {
      setBusy(false)
    }
  }

  const saveSettings = async (settings: unknown) => {
    try {
      replace(await updateApp(app.id, { settings }))
      toast('admin.apps.saved', 'success')
    } catch (err) {
      fail(err)
    }
  }

  return (
    <AdminPage
      title={name}
      description={t(`apps.${app.id}.description`)}
      actions={
        <Link to="/admin/apps" className="inline-flex items-center gap-1.5 rounded-md px-3 py-2 text-sm text-muted hover:bg-surface-3 hover:text-text">
          <Icon name="chevronLeft" size={16} />
          {t('admin.apps.back')}
        </Link>
      }
    >
      <Section title={t('admin.apps.status')}>
        <Switch
          label={t('admin.apps.enabledSwitch')}
          description={t('admin.apps.enabledHint')}
          checked={app.enabled}
          disabled={busy}
          onChange={(v) => void toggle(v)}
        />
        <p className="text-xs text-muted">
          {t('admin.apps.installedInfo', {
            version: app.version,
            date: app.installed_at ? formatDateTime(app.installed_at) : '–',
            name: app.installed_by ? displayName(users[app.installed_by]) : t('admin.apps.unknownUser'),
          })}
        </p>
      </Section>
      <Permissions key={JSON.stringify(app.grants)} app={app} roles={roles} />
      {SettingsForm && <SettingsForm key={JSON.stringify(app.settings)} settings={app.settings} onSave={saveSettings} />}
      <Section title={t('admin.apps.uninstall')} description={t('admin.apps.uninstallHint')}>
        <div>
          <Button variant="danger" onClick={() => setUninstalling(true)}>
            <Icon name="trash" size={16} />
            {t('admin.apps.uninstallButton', { name })}
          </Button>
        </div>
      </Section>
      {uninstalling && (
        <ConfirmDialog
          title={t('admin.apps.uninstallTitle', { name })}
          message={t('admin.apps.uninstallText')}
          confirmLabel={t('admin.apps.uninstall')}
          onConfirm={async () => {
            await uninstallApp(app.id)
            toast('admin.apps.uninstalledToast', 'success', { name })
            await qc.invalidateQueries({ queryKey: ADMIN_APPS_KEY })
          }}
          onClose={() => setUninstalling(false)}
        />
      )}
    </AdminPage>
  )
}

export function AppDetailPage() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const apps = useAdminApps()
  const app = apps.data?.apps.find((a) => a.id === id)
  return (
    <SectionGuard section="apps">
      {apps.isPending ? (
        <div className="p-6">
          <Spinner label={t('app.loading')} />
        </div>
      ) : apps.isError ? (
        <div className="p-6">
          <Alert>{apiErrorText(apps.error)}</Alert>
        </div>
      ) : !app || !app.installed ? (
        <AdminPage title={t('admin.sections.apps')}>
          <EmptyState icon="puzzle" title={t('admin.apps.notInstalledTitle')}>
            <Link to="/admin/apps" className="text-sm text-accent hover:underline">
              {t('admin.apps.back')}
            </Link>
          </EmptyState>
        </AdminPage>
      ) : (
        <AppDetail app={app} roles={apps.data.roles} />
      )}
    </SectionGuard>
  )
}
