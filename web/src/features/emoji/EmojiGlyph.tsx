// Shows a picker value: a Unicode emoji as text, a custom emoji as image.

import type { CustomEmoji } from '../../api/types'
import { useRealtime } from '../../stores/realtime'
import { customId } from './custom'

/** Custom emoji image, sized like the surrounding emoji text. */
export function CustomEmojiImage({ emoji, className = 'h-[1.2em] w-[1.2em]' }: { emoji: CustomEmoji; className?: string }) {
  return (
    <img src={emoji.url} alt={`:${emoji.name}:`} draggable={false} loading="lazy" decoding="async" className={`inline-block object-contain ${className}`} />
  )
}

/** Renders a picker value; unknown custom emojis render nothing. */
export function EmojiGlyph({ value, className }: { value: string; className?: string }) {
  const id = customId(value)
  const emoji = useRealtime((s) => (id ? s.emojis[id] : undefined))
  if (id === null) return <span className={`font-emoji leading-none ${className ?? ''}`}>{value}</span>
  return emoji ? <CustomEmojiImage emoji={emoji} /> : null
}
