// Pinning from the message UI, with failures shown as toasts.

import { setPinned } from '../../api/chat'
import type { MessageView } from '../../api/types'
import { apiErrorText } from '../../i18n'
import { useMessages } from '../../stores/messages'
import { toast } from '../../stores/toasts'

/** Pins an unpinned message or unpins a pinned one. */
export function togglePin(m: MessageView): void {
  const pin = !m.pinned_at
  setPinned(m.id, pin)
    .then((updated) => {
      useMessages.getState().applyUpdated(updated)
      toast(pin ? 'pins.pinnedToast' : 'pins.unpinnedToast', 'success')
    })
    .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
}
