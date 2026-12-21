// The "/roll" commands of the composer: suggestions while typing and the
// command to run on send (null while the Pen & Paper app is off).

import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import type { Conversation } from '../../../api/chat'
import { checkVocabulary, normalizeWord, parseRollCommand, splitCommand, suggestChecks, type RollCommand } from './command'
import { formatBonus, initiativeModifier, saveModifier, skillModifier, modifier, type Ability } from './rules'
import { useActiveCharacter, usePnpSettings, isGameMaster } from './store'
import type { PnpSheet } from '../../../api/apps'

export interface CommandSuggestion {
  id: string
  label: string
  detail: string
  /** Replaces the text from start to the caret. */
  insert: string
  start: number
}

export interface RollCommands {
  suggest: (text: string, caret: number) => CommandSuggestion[]
  parse: (text: string) => RollCommand | null
}

/** The bonus a check adds, for suggestions ("+5"). */
export function checkBonus(sheet: PnpSheet, key: string): string {
  const [kind, arg = ''] = key.split(':')
  switch (kind) {
    case 'skill':
      return formatBonus(skillModifier(sheet, arg))
    case 'save':
      return formatBonus(saveModifier(sheet, arg as Ability))
    case 'ability':
      return formatBonus(modifier(sheet.abilities[arg] ?? 10))
    case 'initiative':
      return formatBonus(initiativeModifier(sheet))
    case 'attack': {
      const a = sheet.attacks.find((x) => x.id === arg)
      return a ? formatBonus(a.bonus) : ''
    }
  }
  return ''
}

export function useRollCommands(conversation: Conversation): RollCommands | null {
  const { t, i18n } = useTranslation()
  const settings = usePnpSettings()
  const character = useActiveCharacter()
  const attacks = character?.sheet.attacks
  const vocabulary = useMemo(() => {
    const languages = (['en', 'de'] as const).map((lng) => {
      const ft = i18n.getFixedT(lng)
      return {
        ability: (k: string) => ft(`apps.pnp.abilities.${k}`),
        abilityShort: (k: string) => ft(`apps.pnp.abilityShort.${k}`),
        skill: (k: string) => ft(`apps.pnp.skills.${k}`),
      }
    })
    return checkVocabulary(languages, attacks ?? [])
  }, [i18n, attacks])

  return useMemo(() => {
    if (!settings) return null
    const checkLabel = (key: string): string => {
      const [kind, arg = ''] = key.split(':')
      switch (kind) {
        case 'skill':
          return t(`apps.pnp.skills.${arg}`)
        case 'save':
          return t('apps.pnp.roll.kinds.save', { name: t(`apps.pnp.abilities.${arg}`) })
        case 'ability':
          return t(`apps.pnp.abilities.${arg}`)
        case 'initiative':
          return t('apps.pnp.roll.kinds.initiative')
        case 'death':
          return t('apps.pnp.roll.kinds.death')
        case 'attack':
          return attacks?.find((a) => a.id === arg)?.name ?? arg
      }
      return key
    }
    const secretAllowed = conversation.kind === 'channel' && (settings.secret_rolls || isGameMaster())
    return {
      suggest: (text, caret) => {
        const before = text.slice(0, caret)
        const word = /^\/([a-z]*)$/i.exec(before)
        if (word) {
          const q = word[1].toLowerCase()
          const list: CommandSuggestion[] = [{ id: 'cmd:roll', label: '/roll', detail: t('apps.pnp.command.roll'), insert: '/roll ', start: 0 }]
          if (secretAllowed) list.push({ id: 'cmd:gmroll', label: '/gmroll', detail: t('apps.pnp.command.gmroll'), insert: '/gmroll ', start: 0 })
          return list.filter((s) => s.label.slice(1).startsWith(q) && s.label.slice(1) !== q)
        }
        const cmd = splitCommand(before)
        if (!cmd || !character) return []
        const m = /^(\S*)$/.exec(cmd.rest)
        // A complete name needs no suggestion: Enter sends it.
        if (!m || !m[1] || /^[\d+-]/.test(m[1]) || vocabulary.has(normalizeWord(m[1]))) return []
        const start = before.length - m[1].length
        return suggestChecks(vocabulary, m[1]).map((s) => {
          const label = checkLabel(s.key)
          return { id: `check:${s.key}`, label, detail: `${checkBonus(character.sheet, s.key)} · ${character.name}`, insert: `${label} `, start }
        })
      },
      parse: (text) => parseRollCommand(text, vocabulary),
    }
  }, [settings, t, attacks, character, vocabulary, conversation.kind])
}
