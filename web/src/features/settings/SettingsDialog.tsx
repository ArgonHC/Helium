// User settings: account, security, appearance, audio, video, notifications, the
// downloads of the desktop and mobile apps and the characters of the WoW Forever app (while it is enabled). The dialog is
// opened from the account panel and stays open across navigation.

import { useTranslation } from 'react-i18next'
import { Dialog } from '../../components/Dialog'
import { Section } from '../../components/form'
import { Tabs } from '../../components/Tabs'
import { useUi, type SettingsTab } from '../../stores/ui'
import { AccountTab } from './AccountTab'
import { AppearanceTab } from './AppearanceTab'
import { AudioTab, VideoTab } from './MediaTabs'
import { NotificationsTab } from './NotificationsTab'
import { SecurityTab } from './SecurityTab'
import { AppDownloads } from '../downloads/AppDownloads'
import { useWoWSettings } from '../apps/wow/store'
import { WoWCharactersTab } from '../apps/wow/WoWCharactersTab'

export function SettingsDialog() {
  const { t } = useTranslation()
  const tab = useUi((s) => s.settings)
  const wow = useWoWSettings() !== null
  if (!tab) return null
  const close = () => useUi.getState().closeSettings()
  const setTab = (next: SettingsTab) => useUi.getState().openSettings(next)
  return (
    <Dialog title={t('settings.title')} onClose={close} size="full" flush>
      <Tabs
        label={t('settings.title')}
        orientation="vertical"
        value={tab}
        onChange={setTab}
        className="h-full"
        tabs={[
          { id: 'account', label: t('settings.tabs.account'), icon: 'user' },
          { id: 'security', label: t('settings.tabs.security'), icon: 'shield' },
          { id: 'appearance', label: t('settings.tabs.appearance'), icon: 'sun' },
          { id: 'audio', label: t('settings.tabs.audio'), icon: 'mic' },
          { id: 'video', label: t('settings.tabs.video'), icon: 'camera' },
          { id: 'notifications', label: t('settings.tabs.notifications'), icon: 'bell' },
          { id: 'downloads', label: t('settings.tabs.downloads'), icon: 'download' },
          ...(wow ? [{ id: 'wow' as const, label: t('settings.tabs.wow'), icon: 'shield' as const }] : []),
        ]}
      >
        <div className="mx-auto flex max-w-3xl flex-col gap-4 p-4 sm:p-6">
          {tab === 'account' && <AccountTab />}
          {tab === 'security' && <SecurityTab />}
          {tab === 'appearance' && <AppearanceTab />}
          {tab === 'audio' && <AudioTab />}
          {tab === 'video' && <VideoTab />}
          {tab === 'notifications' && <NotificationsTab />}
          {tab === 'downloads' && (
            <Section title={t('downloads.title')} description={t('downloads.subtitle', { server: window.location.host })}>
              <AppDownloads />
            </Section>
          )}
          {tab === 'wow' && <WoWCharactersTab />}
        </div>
      </Tabs>
    </Dialog>
  )
}
