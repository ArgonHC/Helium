// i18next setup (English and German). The language follows the account's
// locale when signed in, otherwise the stored choice or the browser.

import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import { isApiError } from '../api/errors'
import type { Locale } from '../api/types'
import de from './de'
import en from './en'

export const LOCALES: Locale[] = ['en', 'de']
const STORAGE_KEY = 'helium.locale'

export function detectLocale(fallback: Locale = 'en'): Locale {
  try {
    const stored = localStorage.getItem(STORAGE_KEY)
    if (stored === 'en' || stored === 'de') return stored
  } catch {
    // Storage disabled.
  }
  for (const lang of typeof navigator !== 'undefined' ? navigator.languages : []) {
    const base = lang.toLowerCase().split('-')[0]
    if (base === 'de' || base === 'en') return base
  }
  return fallback
}

export function setLocale(locale: Locale, persist = true): void {
  if (persist) {
    try {
      localStorage.setItem(STORAGE_KEY, locale)
    } catch {
      // Storage disabled: the choice applies to this tab only.
    }
  }
  if (i18n.language !== locale) void i18n.changeLanguage(locale)
  document.documentElement.lang = locale
}

void i18n.use(initReactI18next).init({
  resources: { en: { translation: en }, de: { translation: de } },
  lng: detectLocale(),
  fallbackLng: 'en',
  supportedLngs: LOCALES,
  interpolation: { escapeValue: false },
  returnNull: false,
})

if (typeof document !== 'undefined') document.documentElement.lang = i18n.language

/** Translates an API or socket error code, falling back to a generic text. */
export function errorText(code: string | undefined, values?: Record<string, unknown>): string {
  const key = `errors.${code ?? 'unknown'}`
  return i18n.exists(key) ? i18n.t(key, values ?? {}) : i18n.t('errors.unknown')
}

/** Human readable text for any error thrown by the API clients. */
export function apiErrorText(err: unknown): string {
  if (isApiError(err)) {
    if (err.code === 'validation_failed' && err.detail) return i18n.t('errors.validationDetail', { detail: err.detail })
    return errorText(err.code, { seconds: err.retryAfter ?? 0 })
  }
  const code = err && typeof err === 'object' && 'code' in err && typeof err.code === 'string' ? err.code : 'unknown'
  return errorText(code)
}

export default i18n
