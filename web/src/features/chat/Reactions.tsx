// Reactions under a message: one chip per emoji with its count (own
// reactions highlighted); clicking a chip adds or removes the own reaction.

import { useTranslation } from 'react-i18next'
import type { MessageView } from '../../api/types'
import { Icon } from '../../components/icons'
import { displayName, useRealtime } from '../../stores/realtime'
import { customId, emojiLabel } from '../emoji/custom'
import { EmojiGlyph } from '../emoji/EmojiGlyph'
import { toggleReaction } from './reactionActions'

const NAMES_SHOWN = 3

export function Reactions({ message, canReact, onAdd }: { message: MessageView; canReact: boolean; onAdd: (anchor: HTMLElement) => void }) {
  const { t } = useTranslation()
  const users = useRealtime((s) => s.users)
  const selfId = useRealtime((s) => s.selfId)
  const emojis = useRealtime((s) => s.emojis)
  // Reactions with a deleted custom emoji disappear with it.
  const reactions = message.reactions.filter((r) => {
    const id = customId(r.emoji)
    return id === null || id in emojis
  })
  if (reactions.length === 0) return null
  return (
    <div className="mt-1 flex flex-wrap items-center gap-1" aria-label={t('reactions.title')} role="group">
      {reactions.map((r) => {
        const own = selfId !== null && r.user_ids.includes(selfId)
        const names = r.user_ids.slice(0, NAMES_SHOWN).map((id) => (id === selfId ? t('reactions.you') : displayName(users[id])))
        const rest = r.user_ids.length - names.length
        const who = rest > 0 ? t('reactions.namesMore', { names: names.join(', '), count: rest }) : names.join(', ')
        const label = emojiLabel(r.emoji, emojis)
        return (
          <button
            key={r.emoji}
            type="button"
            aria-pressed={own}
            disabled={!own && !canReact}
            title={t('reactions.tooltip', { names: who, emoji: label })}
            aria-label={t('reactions.chip', { emoji: label, count: r.user_ids.length })}
            onClick={() => toggleReaction(message, r.emoji)}
            className={`flex h-6 items-center gap-1 rounded-full border px-2 text-xs tabular-nums transition-colors disabled:cursor-default ${own ? 'border-accent bg-accent/15 text-text' : 'border-border bg-surface-2 text-muted enabled:hover:border-faint enabled:hover:text-text'}`}
          >
            <EmojiGlyph value={r.emoji} className="text-sm" />
            {r.user_ids.length}
          </button>
        )
      })}
      {canReact && (
        <button
          type="button"
          title={t('reactions.add')}
          aria-label={t('reactions.add')}
          onClick={(e) => onAdd(e.currentTarget)}
          className="flex h-6 items-center rounded-full border border-transparent px-1.5 text-faint opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 hover:border-border hover:text-text focus:opacity-100"
        >
          <Icon name="smile" size={14} />
          <Icon name="plus" size={10} />
        </button>
      )}
    </div>
  )
}
