// Reaction changes from the message UI, with failures shown as toasts.

import type { MessageView } from '../../api/types'
import { apiErrorText } from '../../i18n'
import { useMessages } from '../../stores/messages'
import { toast } from '../../stores/toasts'

/** Adds or removes the own reaction and reports failures. */
export function toggleReaction(message: MessageView, emoji: string): void {
  useMessages
    .getState()
    .toggleReaction(message, emoji)
    .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
}
