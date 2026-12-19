// Admin settings of WoW Forever: the Blizzard API client (the secret is
// write-only), the default region, the character limit and the voice tag.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Section, SelectField, Slider, Switch } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Button, Tag, TextField } from '../../../components/ui'
import type { AppSettingsFormProps } from '../raid/RaidSettingsForm'
import { MAX_WOW_CHARACTERS, MIN_WOW_CHARACTERS, parseWoWAdminSettings, WOW_REGIONS, type WoWAdminSettings } from './settings'

const PORTAL = 'https://develop.battle.net/access/clients'

export function WoWSettingsForm({ settings, onSave }: AppSettingsFormProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<WoWAdminSettings>(() => parseWoWAdminSettings(settings))
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const stored = parseWoWAdminSettings(settings)
  const configured = stored.client_id !== '' && stored.has_client_secret
  const needsSecret = draft.client_id.trim() !== '' && !draft.has_client_secret && secret.trim() === ''
  const clientChanged = draft.client_id.trim() !== stored.client_id

  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (needsSecret || (clientChanged && draft.client_id.trim() !== '' && secret.trim() === '')) return
    setBusy(true)
    try {
      await onSave({
        region: draft.region,
        client_id: draft.client_id.trim(),
        client_secret: secret.trim() || null,
        max_characters: draft.max_characters,
        show_in_voice: draft.show_in_voice,
      })
      setSecret('')
    } finally {
      setBusy(false)
    }
  }

  const secretMissing = needsSecret || (clientChanged && draft.client_id.trim() !== '' && secret.trim() === '')

  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <Section
        title={t('apps.wow.admin.api')}
        description={t('apps.wow.admin.apiHint')}
        actions={<Tag tone={configured ? 'success' : 'warning'}>{t(configured ? 'apps.wow.admin.configured' : 'apps.wow.admin.notConfigured')}</Tag>}
      >
        <ol className="flex list-decimal flex-col gap-1 pl-5 text-sm text-muted">
          <li>
            {t('apps.wow.admin.step1')}{' '}
            <a href={PORTAL} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-0.5 text-accent hover:underline">
              develop.battle.net
              <Icon name="external" size={12} />
            </a>
          </li>
          <li>{t('apps.wow.admin.step2')}</li>
          <li>{t('apps.wow.admin.step3')}</li>
        </ol>
        <div className="grid gap-3 sm:grid-cols-2">
          <TextField
            label={t('apps.wow.admin.clientId')}
            value={draft.client_id}
            maxLength={128}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setDraft((d) => ({ ...d, client_id: e.target.value }))}
          />
          <TextField
            label={t('apps.wow.admin.clientSecret')}
            type="password"
            value={secret}
            maxLength={256}
            autoComplete="new-password"
            placeholder={stored.has_client_secret && !clientChanged ? t('apps.wow.admin.secretStored') : ''}
            hint={stored.has_client_secret && !clientChanged ? t('apps.wow.admin.secretKeep') : undefined}
            error={secretMissing ? t('apps.wow.admin.secretRequired') : null}
            onChange={(e) => setSecret(e.target.value)}
          />
        </div>
      </Section>
      <Section title={t('apps.wow.admin.members')}>
        <SelectField
          label={t('apps.wow.admin.region')}
          hint={t('apps.wow.admin.regionHint')}
          value={draft.region}
          onChange={(e) => setDraft((d) => ({ ...d, region: e.target.value as WoWAdminSettings['region'] }))}
          options={WOW_REGIONS.map((r) => ({ value: r, label: t(`apps.wow.regions.${r}`) }))}
        />
        <Slider
          label={t('apps.wow.admin.maxCharacters')}
          min={MIN_WOW_CHARACTERS}
          max={MAX_WOW_CHARACTERS}
          value={draft.max_characters}
          display={String(draft.max_characters)}
          onChange={(v) => setDraft((d) => ({ ...d, max_characters: v }))}
        />
        <Switch
          label={t('apps.wow.admin.showInVoice')}
          description={t('apps.wow.admin.showInVoiceHint')}
          checked={draft.show_in_voice}
          onChange={(v) => setDraft((d) => ({ ...d, show_in_voice: v }))}
        />
      </Section>
      <div>
        <Button type="submit" disabled={busy || secretMissing}>
          {busy ? t('apps.wow.admin.checking') : t('admin.apps.saveSettings')}
        </Button>
      </div>
    </form>
  )
}
