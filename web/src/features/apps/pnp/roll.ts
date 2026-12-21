// Dice roll data of messages and secret rolls.

import { useTranslation } from 'react-i18next'
import type { PnpRoll } from '../../../api/apps'

/** Reads roll data from a message (null when it is not a roll). */
export function asRoll(data: unknown): PnpRoll | null {
  if (!data || typeof data !== 'object') return null
  const r = data as Partial<PnpRoll>
  return r.type === 'roll' && Array.isArray(r.results) && typeof r.notation === 'string' ? (r as PnpRoll) : null
}

/** The heading of a roll ("Lia · Stealth", "Fireball"). */
export function useRollTitle(roll: PnpRoll): string {
  const { t } = useTranslation()
  const parts: string[] = []
  if (roll.character) parts.push(roll.character.name)
  if (roll.kind) {
    const name =
      roll.kind === 'skill'
        ? t(`apps.pnp.skills.${roll.name ?? ''}`, { defaultValue: roll.name ?? '' })
        : roll.kind === 'check' || roll.kind === 'save'
          ? t(`apps.pnp.abilities.${roll.name ?? ''}`, { defaultValue: roll.name ?? '' })
          : (roll.name ?? '')
    parts.push(t(`apps.pnp.roll.kinds.${roll.kind}`, { name }))
  }
  if (roll.label) parts.push(roll.label)
  return parts.join(' · ')
}
