import { useTranslation } from 'react-i18next'
import { useUi } from '../stores/ui'
import { IconButton } from './ui'

/** Opens the member list on screens where it is not docked. */
export function MembersToggle({ className = '' }: { className?: string }) {
  const { t } = useTranslation()
  return <IconButton icon="users" label={t('members.open')} className={`lg:hidden ${className}`} onClick={() => useUi.getState().setMembersOpen(true)} />
}
