// A dice roll as a card: what was rolled, every die (dropped and rerolled
// dice struck through), the total, and natural 20s and 1s.

import { useTranslation } from 'react-i18next'
import type { PnpResult, PnpRoll } from '../../../api/apps'
import { Icon } from '../../../components/icons'
import { useRollTitle } from './roll'

function Dice({ result }: { result: PnpResult }) {
  const { t } = useTranslation()
  return (
    <span className="flex flex-wrap items-center gap-1">
      {result.terms.map((term, i) => (
        <span key={i} className="flex flex-wrap items-center gap-1">
          {(i > 0 || term.sign < 0) && <span className="text-muted">{term.sign < 0 ? '−' : '+'}</span>}
          {term.dice ? (
            term.dice.map((d, j) => {
              const counted = !d.dropped && !d.rerolled
              const max = counted && d.value === term.sides
              const min = counted && d.value === 1
              const notes = [d.dropped && t('apps.pnp.roll.dropped'), d.rerolled && t('apps.pnp.roll.rerolled'), d.exploded && t('apps.pnp.roll.exploded')]
                .filter(Boolean)
                .join(', ')
              const label = t('apps.pnp.roll.die', { sides: term.sides, value: d.value }) + (notes ? ` (${notes})` : '')
              return (
                <span
                  key={j}
                  title={label}
                  aria-label={label}
                  className={`inline-flex h-6 min-w-6 items-center justify-center rounded border px-1 text-xs font-semibold tabular-nums ${
                    !counted
                      ? 'border-border text-faint line-through opacity-60'
                      : max
                        ? 'border-success/60 bg-success/15 text-success'
                        : min
                          ? 'border-danger/60 bg-danger/15 text-danger'
                          : 'border-border bg-surface-3 text-text'
                  }`}
                >
                  {d.value}
                  {d.exploded && '!'}
                </span>
              )
            })
          ) : (
            <span className="text-xs font-semibold tabular-nums">{term.value}</span>
          )}
        </span>
      ))}
    </span>
  )
}

function ResultRow({ result, label, big }: { result: PnpResult; label?: string; big: boolean }) {
  const { t } = useTranslation()
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      {label && <span className="w-16 shrink-0 text-xs font-medium text-muted">{label}</span>}
      <code className="text-xs text-muted">{result.notation}</code>
      <Dice result={result} />
      <span className="ml-auto flex items-baseline gap-1">
        <span className="sr-only">{t('apps.pnp.roll.total')}</span>
        <span className={`font-bold tabular-nums ${big ? 'text-2xl' : 'text-lg'}`}>{result.total}</span>
      </span>
    </div>
  )
}

export function RollCard({ roll, compact = false }: { roll: PnpRoll; compact?: boolean }) {
  const { t } = useTranslation()
  const title = useRollTitle(roll)
  const first = roll.results[0]
  const natural = roll.results.length === 1 ? first?.natural : undefined
  const attack = roll.kind === 'attack'
  return (
    <div className={`mt-1 flex max-w-xl flex-col gap-1.5 rounded-lg border border-border bg-surface-2 ${compact ? 'p-2' : 'p-3'}`}>
      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <Icon name={attack ? 'sword' : 'dice'} size={16} className="text-accent" />
        {title && <span className="font-semibold">{title}</span>}
        {roll.mode && (
          <span
            className={`rounded px-1.5 py-0.5 text-[11px] font-semibold ${roll.mode === 'adv' ? 'bg-success/15 text-success' : 'bg-danger/15 text-danger'}`}
          >
            {t(roll.mode === 'adv' ? 'apps.pnp.roll.advantage' : 'apps.pnp.roll.disadvantage')}
          </span>
        )}
        {roll.secret && (
          <span className="inline-flex items-center gap-1 rounded bg-warning/15 px-1.5 py-0.5 text-[11px] font-semibold text-warning">
            <Icon name="eye" size={12} />
            {t('apps.pnp.roll.secret')}
          </span>
        )}
      </p>
      {roll.results.map((r, i) => (
        <ResultRow
          key={i}
          result={r}
          label={attack ? t('apps.pnp.roll.attack') : roll.results.length > 1 ? t('apps.pnp.roll.number', { n: i + 1 }) : undefined}
          big={roll.results.length === 1 && !compact}
        />
      ))}
      {roll.damage?.map((r, i) => (
        <ResultRow key={`d${i}`} result={r} label={t('apps.pnp.roll.damage')} big={false} />
      ))}
      {roll.results.length > 1 && <p className="text-xs text-muted">{t('apps.pnp.roll.sum', { sum: roll.results.reduce((n, r) => n + r.total, 0) })}</p>}
      {natural === 20 && <p className="text-xs font-semibold text-success">{t(attack ? 'apps.pnp.roll.critHit' : 'apps.pnp.roll.critSuccess')}</p>}
      {natural === 1 && <p className="text-xs font-semibold text-danger">{t('apps.pnp.roll.critFail')}</p>}
    </div>
  )
}
