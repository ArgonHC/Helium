// Admin settings of Pen & Paper: how many characters a member may keep,
// whether players may roll secretly, and what players see of NPCs.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Section, Slider, Switch } from '../../../components/form'
import { Button } from '../../../components/ui'
import type { AppSettingsFormProps } from '../raid/RaidSettingsForm'
import { MAX_CHARACTERS, MIN_CHARACTERS, parsePnpSettings, type PnpSettings } from './rules'

export function PnpSettingsForm({ settings, onSave }: AppSettingsFormProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<PnpSettings>(() => parsePnpSettings(settings))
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
      <Section title={t('apps.pnp.admin.characters')} description={t('apps.pnp.admin.charactersHint')}>
        <Slider
          label={t('apps.pnp.admin.maxCharacters')}
          min={MIN_CHARACTERS}
          max={MAX_CHARACTERS}
          value={draft.max_characters}
          display={t('apps.pnp.admin.characterCount', { count: draft.max_characters })}
          onChange={(max_characters) => setDraft((d) => ({ ...d, max_characters }))}
        />
      </Section>
      <Section title={t('apps.pnp.admin.table')} description={t('apps.pnp.admin.tableHint')}>
        <Switch
          label={t('apps.pnp.admin.secretRolls')}
          description={t('apps.pnp.admin.secretRollsHint')}
          checked={draft.secret_rolls}
          onChange={(secret_rolls) => setDraft((d) => ({ ...d, secret_rolls }))}
        />
        <Switch
          label={t('apps.pnp.admin.revealNpcs')}
          description={t('apps.pnp.admin.revealNpcsHint')}
          checked={draft.reveal_npcs}
          onChange={(reveal_npcs) => setDraft((d) => ({ ...d, reveal_npcs }))}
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
