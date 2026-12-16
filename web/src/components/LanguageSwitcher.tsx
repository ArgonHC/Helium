import { useTranslation } from 'react-i18next'
import { updateMe } from '../api/me'
import type { Locale } from '../api/types'
import { LOCALES, setLocale } from '../i18n'
import { useSession } from '../stores/session'

const NAMES: Record<Locale, string> = { en: 'English', de: 'Deutsch' }

/** Language picker; signed-in users also store the choice in their account. */
export function LanguageSwitcher() {
  const { t, i18n } = useTranslation()
  const status = useSession((s) => s.status)
  const onChange = (value: string) => {
    const locale = value as Locale
    setLocale(locale)
    if (status === 'authenticated') {
      updateMe({ locale })
        .then((user) => useSession.getState().setUser(user))
        .catch((err: unknown) => console.warn('saving the language failed', err))
    }
  }
  return (
    <label className="inline-flex items-center gap-1.5">
      <span className="sr-only">{t('app.language')}</span>
      <select
        value={i18n.language}
        onChange={(e) => onChange(e.target.value)}
        className="rounded border border-border bg-surface-2 px-1.5 py-0.5 text-xs text-muted"
      >
        {LOCALES.map((l) => (
          <option key={l} value={l}>
            {NAMES[l]}
          </option>
        ))}
      </select>
    </label>
  )
}
