import { useTranslation } from 'react-i18next'
import { useUi } from '../stores/ui'
import { IconButton } from './ui'

/** Opens the channel sidebar on small screens. */
export function SidebarToggle() {
  const { t } = useTranslation()
  return <IconButton icon="list" label={t('app.openNavigation')} className="md:hidden" onClick={() => useUi.getState().setSidebarOpen(true)} />
}
