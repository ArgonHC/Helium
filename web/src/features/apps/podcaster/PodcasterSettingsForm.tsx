// Admin settings of the Podcaster: how long a recording may run and how
// long finished recordings are kept. Recordings themselves are on the
// Recordings page of the admin area.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Section, Slider } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Button } from '../../../components/ui'
import type { AppSettingsFormProps } from '../raid/RaidSettingsForm'
import { MAX_DURATION_MINUTES, MAX_RETENTION_DAYS, MIN_DURATION_MINUTES, formatMinutes, parsePodcasterSettings, type PodcasterSettings } from './settings'

export function PodcasterSettingsForm({ settings, onSave }: AppSettingsFormProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<PodcasterSettings>(() => parsePodcasterSettings(settings))
  const [busy, setBusy] = useState(false)

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await onSave(draft)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={save} className="flex flex-col gap-4">
      <Section
        title={t('apps.podcaster.admin.recording')}
        description={t('apps.podcaster.admin.recordingHint')}
        actions={
          <Link to="/admin/recordings" className="inline-flex items-center gap-1.5 text-sm text-accent hover:underline">
            <Icon name="record" size={14} />
            {t('apps.podcaster.admin.openRecordings')}
          </Link>
        }
      >
        <Slider
          label={t('apps.podcaster.admin.maxDuration')}
          hint={t('apps.podcaster.admin.maxDurationHint')}
          min={MIN_DURATION_MINUTES}
          max={MAX_DURATION_MINUTES}
          step={10}
          value={draft.max_duration_minutes}
          display={formatMinutes(t, draft.max_duration_minutes)}
          onChange={(max_duration_minutes) => setDraft((d) => ({ ...d, max_duration_minutes }))}
        />
        <Slider
          label={t('apps.podcaster.admin.retention')}
          hint={t('apps.podcaster.admin.retentionHint')}
          min={0}
          max={MAX_RETENTION_DAYS}
          step={1}
          value={draft.retention_days}
          display={draft.retention_days === 0 ? t('apps.podcaster.admin.keepForever') : t('apps.podcaster.admin.days', { count: draft.retention_days })}
          onChange={(retention_days) => setDraft((d) => ({ ...d, retention_days }))}
        />
      </Section>
      <div className="flex justify-end">
        <Button type="submit" busy={busy}>
          {t('admin.apps.saveSettings')}
        </Button>
      </div>
    </form>
  )
}
