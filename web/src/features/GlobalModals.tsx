// Renders the dialog requested through the UI store (stores/ui.ts), so that
// menus can open dialogs that outlive them.

import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '../components/Dialog'
import { useSession } from '../stores/session'
import { useUi } from '../stores/ui'
import { ChannelDialog, DeleteChannelDialog } from './channels/ChannelDialog'
import { ShortcutsDialog } from './shortcuts/ShortcutsDialog'
import { QuickSwitcher } from './switcher/QuickSwitcher'
import { BanDialog, KickDialog, MoveDialog, ProfileDialog, TimeoutDialog } from './users/UserDialogs'

export function GlobalModals() {
  const modal = useUi((s) => s.modal)
  const close = useUi((s) => s.closeModal)
  if (!modal) return null
  // A new request (even of the same kind) starts with fresh dialog state.
  const key = JSON.stringify(modal)
  switch (modal.kind) {
    case 'profile':
      return <ProfileDialog key={key} userId={modal.userId} onClose={close} />
    case 'kick':
      return <KickDialog key={key} userId={modal.userId} onClose={close} />
    case 'ban':
      return <BanDialog key={key} userId={modal.userId} onClose={close} />
    case 'timeout':
      return <TimeoutDialog key={key} userId={modal.userId} onClose={close} />
    case 'move':
      return <MoveDialog key={key} userId={modal.userId} onClose={close} />
    case 'createChannel':
      return <ChannelDialog key={key} parentId={modal.parentId} kind={modal.channelKind} temporary={modal.temporary} onClose={close} />
    case 'editChannel':
      return <ChannelDialog key={key} channelId={modal.channelId} tab={modal.tab} onClose={close} />
    case 'deleteChannel':
      return <DeleteChannelDialog key={key} channelId={modal.channelId} onClose={close} />
    case 'switcher':
      return <QuickSwitcher key={key} onClose={close} />
    case 'shortcuts':
      return <ShortcutsDialog key={key} onClose={close} />
    case 'signOut':
      return <SignOutDialog key={key} onClose={close} />
  }
}

function SignOutDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  return (
    <ConfirmDialog
      title={t('auth.signOutConfirm.title')}
      message={t('auth.signOutConfirm.message')}
      confirmLabel={t('auth.signOut')}
      onConfirm={() => useSession.getState().signOut()}
      onClose={onClose}
    />
  )
}
