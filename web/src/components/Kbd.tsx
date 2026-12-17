// Keyboard keys and key combinations in shortcut hints. Modifiers follow
// the platform's conventions (⌘ ⌥ ⇧ on Apple devices).

import { Fragment } from 'react'
import { useTranslation } from 'react-i18next'
import { isApple, type KeyName } from '../app/shortcuts'

/** A key on the keyboard. */
export function Kbd({ children }: { children: string }) {
  return (
    <kbd className="inline-flex min-w-5 justify-center rounded border border-border bg-surface px-1 font-sans text-[11px] leading-4 font-medium text-muted">
      {children}
    </kbd>
  )
}

/** Keys pressed together, e.g. Ctrl + K. */
export function KeyCombo({ keys }: { keys: KeyName[] }) {
  const { t } = useTranslation()
  const apple = isApple()
  const label = (key: KeyName): string => {
    switch (key) {
      case 'mod':
        return apple ? '⌘' : t('shortcuts.keys.ctrl')
      case 'alt':
        return apple ? '⌥' : 'Alt'
      case 'shift':
        return apple ? '⇧' : t('shortcuts.keys.shift')
      case 'up':
        return '↑'
      case 'down':
        return '↓'
      default:
        return key
    }
  }
  return (
    <span className="inline-flex items-center gap-1">
      {keys.map((k, i) => (
        <Fragment key={k}>
          {i > 0 && <span className="text-faint">+</span>}
          <Kbd>{label(k)}</Kbd>
        </Fragment>
      ))}
    </span>
  )
}
