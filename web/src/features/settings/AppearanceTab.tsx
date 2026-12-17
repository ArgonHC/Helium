// Appearance settings: color theme and member list layout. Both apply to
// this device only.

import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Section } from '../../components/form'
import { Icon, type IconName } from '../../components/icons'
import { usePrefs, type Theme } from '../../stores/prefs'
import { useUi } from '../../stores/ui'

const THEMES: { value: Theme; icon: IconName }[] = [
  { value: 'system', icon: 'screen' },
  { value: 'dark', icon: 'moon' },
  { value: 'light', icon: 'sun' },
]

export function AppearanceTab() {
  const { t } = useTranslation()
  const theme = usePrefs((s) => s.device.theme)
  const compact = useUi((s) => s.membersCompact)
  return (
    <>
      <Section title={t('settings.appearance.theme')} description={t('settings.appearance.themeHint')}>
        <Choices
          label={t('settings.appearance.theme')}
          value={theme}
          onChange={(v) => usePrefs.getState().updateDevice({ theme: v })}
          options={THEMES.map((o) => ({ value: o.value, icon: o.icon, label: t(`settings.appearance.themes.${o.value}`) }))}
        />
      </Section>
      <Section title={t('settings.appearance.members')} description={t('settings.appearance.membersHint')}>
        <Choices
          label={t('settings.appearance.membersLayout')}
          value={compact ? 'compact' : 'full'}
          onChange={(v) => useUi.getState().setMembersCompact(v === 'compact')}
          options={[
            { value: 'full', icon: 'list', label: t('settings.appearance.membersLayouts.full') },
            { value: 'compact', icon: 'users', label: t('settings.appearance.membersLayouts.compact') },
          ]}
        />
      </Section>
    </>
  )
}

function Choices<T extends string>({
  label,
  value,
  options,
  onChange,
}: {
  label: string
  value: T
  options: { value: T; label: string; icon: IconName }[]
  onChange: (value: T) => void
}) {
  const name = useId()
  return (
    <fieldset>
      <legend className="sr-only">{label}</legend>
      <div className="grid gap-2 sm:grid-cols-3">
        {options.map((o) => (
          <label
            key={o.value}
            className={`flex cursor-pointer items-center gap-2 rounded-md border px-3 py-2.5 text-sm has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-accent ${
              value === o.value ? 'border-accent bg-accent/10 text-text' : 'border-border text-muted hover:bg-surface-2 hover:text-text'
            }`}
          >
            <input type="radio" name={name} value={o.value} checked={value === o.value} onChange={() => onChange(o.value)} className="sr-only" />
            <Icon name={o.icon} size={16} />
            {o.label}
          </label>
        ))}
      </div>
    </fieldset>
  )
}
