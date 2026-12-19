// Admin settings of the Soundboard: the cooldown between two sounds of a
// member, the longest sound that can be uploaded, and the sound library.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Section, Slider } from '../../../components/form'
import { Button } from '../../../components/ui'
import type { AppSettingsFormProps } from '../raid/RaidSettingsForm'
import { MAX_COOLDOWN, MAX_SOUND_SECONDS, MIN_COOLDOWN, MIN_SOUND_SECONDS, parseSoundboardSettings, type SoundboardSettings } from './settings'
import { SoundLibrary } from './SoundLibrary'

export function SoundboardSettingsForm({ settings, onSave }: AppSettingsFormProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<SoundboardSettings>(() => parseSoundboardSettings(settings))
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
    <>
      <form onSubmit={save} className="flex flex-col gap-4">
        <Section title={t('apps.soundboard.admin.playback')} description={t('apps.soundboard.admin.playbackHint')}>
          <Slider
            label={t('apps.soundboard.admin.cooldown')}
            hint={t('apps.soundboard.admin.cooldownHint')}
            min={MIN_COOLDOWN}
            max={MAX_COOLDOWN}
            step={1}
            value={draft.cooldown_seconds}
            display={t('apps.soundboard.admin.seconds', { count: draft.cooldown_seconds })}
            onChange={(cooldown_seconds) => setDraft((d) => ({ ...d, cooldown_seconds }))}
          />
          <Slider
            label={t('apps.soundboard.admin.maxDuration')}
            hint={t('apps.soundboard.admin.maxDurationHint')}
            min={MIN_SOUND_SECONDS}
            max={MAX_SOUND_SECONDS}
            step={1}
            value={draft.max_duration_seconds}
            display={t('apps.soundboard.admin.seconds', { count: draft.max_duration_seconds })}
            onChange={(max_duration_seconds) => setDraft((d) => ({ ...d, max_duration_seconds }))}
          />
        </Section>
        <div className="flex justify-end">
          <Button type="submit" busy={busy}>
            {t('admin.apps.saveSettings')}
          </Button>
        </div>
      </form>
      <Section title={t('apps.soundboard.library.title')} description={t('apps.soundboard.library.description')}>
        <SoundLibrary />
      </Section>
    </>
  )
}
