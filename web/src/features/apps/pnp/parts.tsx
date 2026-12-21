// Small pieces of the Pen & Paper app: figure tokens and the colour picker.

import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Icon } from '../../../components/icons'
import { COLORS, contrastText, initials } from './rules'

/** A round token with the initials of a figure. */
export function Token({ name, color, size = 32, down = false }: { name: string; color: string; size?: number; down?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={`flex shrink-0 items-center justify-center rounded-full font-bold ring-2 ring-black/30 select-none ${down ? 'opacity-50 grayscale' : ''}`}
      style={{ width: size, height: size, background: color, color: contrastText(color), fontSize: Math.max(9, Math.round(size * 0.38)) }}
    >
      {initials(name)}
    </span>
  )
}

/** Swatches of the token colours. */
export function ColorPicker({ label, value, onChange }: { label: string; value: string; onChange: (color: string) => void }) {
  const { t } = useTranslation()
  const id = useId()
  return (
    <div role="radiogroup" aria-labelledby={id} className="flex flex-col gap-1.5">
      <span id={id} className="text-xs font-semibold tracking-wide text-muted uppercase">
        {label}
      </span>
      <div className="flex flex-wrap gap-1.5">
        {COLORS.map((c, i) => {
          const on = c.toLowerCase() === value.toLowerCase()
          return (
            <button
              key={c}
              type="button"
              role="radio"
              aria-checked={on}
              aria-label={t('apps.pnp.color', { n: i + 1 })}
              onClick={() => onChange(c)}
              className={`flex h-7 w-7 items-center justify-center rounded-full ring-offset-2 ring-offset-surface ${on ? 'ring-2 ring-text' : 'hover:ring-2 hover:ring-border'}`}
              style={{ background: c, color: contrastText(c) }}
            >
              {on && <Icon name="check" size={14} />}
            </button>
          )
        })}
      </div>
    </div>
  )
}
