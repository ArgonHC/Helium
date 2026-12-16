// Server settings form, generated from the schema in
// features/admin/serverSettings.ts. Only changed keys are sent.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { getServerSettings, updateServerSettings, type ServerSettings } from '../../api/admin'
import { isApiError } from '../../api/errors'
import { Section, SelectField, Switch, TextArea } from '../../components/form'
import { Alert, Button, Spinner, TextField } from '../../components/ui'
import { parseMimeList, SETTING_GROUPS, settingId, settingsDiff, type SettingField } from '../../features/admin/serverSettings'
import { apiErrorText } from '../../i18n'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

interface FieldProps {
  field: SettingField
  value: unknown
  error: string | null
  onChange: (value: unknown) => void
}

function SettingInput({ field, value, error, onChange }: FieldProps) {
  const { t } = useTranslation()
  const id = settingId(field.key)
  const label = t(`admin.settings.fields.${id}.label`)
  const hint = t(`admin.settings.fields.${id}.hint`)
  const channels = useRealtime((s) => s.channels)

  switch (field.kind) {
    case 'bool':
      return (
        <div>
          <Switch label={label} description={hint} checked={value === true} onChange={onChange} />
          {error && <p className="mt-1 text-xs text-danger">{error}</p>}
        </div>
      )
    case 'text':
      return field.multiline ? (
        <TextArea label={label} hint={hint} error={error} value={typeof value === 'string' ? value : ''} maxLength={field.max} onChange={(e) => onChange(e.target.value)} />
      ) : (
        <TextField label={label} hint={hint} error={error} value={typeof value === 'string' ? value : ''} maxLength={field.max} onChange={(e) => onChange(e.target.value)} />
      )
    case 'select':
      return (
        <SelectField
          label={label}
          hint={hint}
          error={error}
          value={typeof value === 'string' ? value : ''}
          onChange={(e) => onChange(e.target.value)}
          options={field.options.map((o) => ({ value: o, label: t(`admin.settings.options.${id}.${o}`) }))}
        />
      )
    case 'int': {
      const scale = field.scale ?? 1
      const shown = typeof value === 'number' ? Math.round(value / scale) : ''
      return (
        <TextField
          label={`${label} (${t(`admin.settings.units.${field.unit}`)})`}
          hint={hint}
          error={error}
          type="number"
          inputMode="numeric"
          min={field.min}
          max={field.max}
          value={shown}
          onChange={(e) => {
            const n = Number(e.target.value)
            onChange(e.target.value === '' || !Number.isFinite(n) ? null : Math.round(n) * scale)
          }}
        />
      )
    }
    case 'list':
      return (
        <ListInput label={label} hint={hint} error={error} value={Array.isArray(value) ? (value as string[]) : []} onChange={onChange} />
      )
    case 'channel': {
      const voice = Object.values(channels)
        .filter((c) => c.kind === 'voice')
        .sort((a, b) => a.position - b.position)
      return (
        <SelectField
          label={label}
          hint={hint}
          error={error}
          value={typeof value === 'string' ? value : ''}
          onChange={(e) => onChange(e.target.value || null)}
          options={[{ value: '', label: t('admin.settings.noAfk') }, ...voice.map((c) => ({ value: c.id, label: c.name }))]}
        />
      )
    }
  }
}

/** Text area for a list; parsed when it loses focus so typing stays free. */
function ListInput({ label, hint, error, value, onChange }: { label: string; hint: string; error: string | null; value: string[]; onChange: (v: string[]) => void }) {
  const [text, setText] = useState(value.join('\n'))
  return (
    <TextArea
      label={label}
      hint={hint}
      error={error}
      rows={4}
      value={text}
      spellCheck={false}
      onChange={(e) => {
        setText(e.target.value)
        onChange(parseMimeList(e.target.value))
      }}
      onBlur={() => setText(parseMimeList(text).join('\n'))}
    />
  )
}

function SettingsForm({ saved }: { saved: ServerSettings }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [draft, setDraft] = useState<ServerSettings>(saved)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const changes = settingsDiff(saved, draft)
  const dirty = Object.keys(changes).length > 0

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!dirty) return
    setBusy(true)
    setError(null)
    try {
      const next = await updateServerSettings(changes)
      qc.setQueryData(['admin', 'settings'], next)
      setDraft(next)
      toast('admin.settings.saved', 'success', { count: Object.keys(changes).length })
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-4 pb-20">
      {SETTING_GROUPS.map((g) => (
        <Section key={g.id} title={t(`admin.settings.groups.${g.id}.title`)} description={t(`admin.settings.groups.${g.id}.hint`)}>
          <div className="grid gap-4 md:grid-cols-2">
            {g.fields.map((f) => (
              <div key={f.key} className={f.kind === 'bool' || f.kind === 'list' || (f.kind === 'text' && f.multiline) ? 'md:col-span-2' : ''}>
                <SettingInput
                  field={f}
                  value={draft[f.key]}
                  error={error?.field === f.key ? error.text : null}
                  onChange={(v) => setDraft((d) => ({ ...d, [f.key]: v }))}
                />
              </div>
            ))}
          </div>
        </Section>
      ))}
      <div className="sticky bottom-0 z-10 -mx-1 flex flex-wrap items-center justify-end gap-3 rounded-lg border border-border bg-surface-2/95 px-4 py-3 shadow-lg backdrop-blur">
        {error && <p className="mr-auto text-sm text-danger">{error.text}</p>}
        {!error && dirty && <p className="mr-auto text-sm text-muted">{t('admin.settings.unsaved', { count: Object.keys(changes).length })}</p>}
        <Button variant="ghost" disabled={!dirty || busy} onClick={() => setDraft(saved)}>
          {t('admin.settings.reset')}
        </Button>
        <Button type="submit" busy={busy} disabled={!dirty}>
          {t('ui.save')}
        </Button>
      </div>
    </form>
  )
}

export function SettingsPage() {
  const { t } = useTranslation()
  const settings = useQuery({ queryKey: ['admin', 'settings'], queryFn: getServerSettings, staleTime: Infinity })
  return (
    <SectionGuard section="settings">
      <AdminPage title={t('admin.sections.settings')} description={t('admin.settings.description')}>
        {settings.isLoading && (
          <div className="flex justify-center py-8">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {settings.isError && <Alert>{apiErrorText(settings.error)}</Alert>}
        {settings.data && <SettingsForm saved={settings.data} />}
      </AdminPage>
    </SectionGuard>
  )
}
