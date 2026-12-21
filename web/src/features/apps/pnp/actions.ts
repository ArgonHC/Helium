// Pen & Paper actions shared by the composer, the character sheet and the
// table: rolling dice into a conversation and reporting failures.

import { pnpRoll, type PnpRollRequest } from '../../../api/apps'
import type { Conversation } from '../../../api/chat'
import { apiErrorText } from '../../../i18n'
import { useMessages } from '../../../stores/messages'
import { toast } from '../../../stores/toasts'

export type RollOptions = Omit<PnpRollRequest, 'channel_id' | 'dm_id'>

/** Rolls into a conversation; the message arrives as message.created too. */
export async function rollInto(conversation: Conversation, opts: RollOptions): Promise<boolean> {
  try {
    const res = await pnpRoll({ ...opts, ...(conversation.kind === 'channel' ? { channel_id: conversation.id } : { dm_id: conversation.id }) })
    if (res.message) useMessages.getState().applyCreated(res.message)
    return true
  } catch (err) {
    toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    return false
  }
}

/** Runs an action and reports a failure as a toast. */
export async function attempt(fn: () => Promise<unknown>): Promise<boolean> {
  try {
    await fn()
    return true
  } catch (err) {
    toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    return false
  }
}
