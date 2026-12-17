import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, Outlet, useLocation, useParams } from 'react-router'
import { Permission, hasPermission } from '../../api/permissions'
import { Icon } from '../../components/icons'
import { MembersToggle } from '../../components/MembersToggle'
import { SidebarToggle } from '../../components/SidebarToggle'
import { Alert, IconButton, Spinner } from '../../components/ui'
import { Sidebar } from '../../features/channels/Sidebar'
import { ConversationView } from '../../features/chat/ConversationView'
import { GlobalModals } from '../../features/GlobalModals'
import { SettingsDialog } from '../../features/settings/SettingsDialog'
import { MemberList } from '../../features/users/MemberList'
import { UserAvatar } from '../../features/users/UserAvatar'
import { VoiceStage } from '../../features/voice/VoiceStage'
import { useCalls } from '../../stores/calls'
import { displayName, useRealtime } from '../../stores/realtime'
import { useUi } from '../../stores/ui'
import { CallLayer } from './CallLayer'

function ConnectionBanner() {
  const { t } = useTranslation()
  const status = useRealtime((s) => s.status)
  const ready = useRealtime((s) => s.ready)
  if (status === 'ready' || (!ready && status === 'connecting')) return null
  return (
    <div role="status" className="bg-warning/15 px-4 py-1.5 text-center text-sm text-warning">
      {t(status === 'stopped' ? 'connection.stopped' : 'connection.reconnecting')}
    </div>
  )
}

function UpdateNotice() {
  const { t } = useTranslation()
  const notice = useRealtime((s) => s.updateNotice)
  if (!notice) return null
  return (
    <div role="status" className="flex flex-wrap items-center justify-center gap-3 bg-accent/15 px-4 py-1.5 text-sm">
      <span>{t('admin.updateAvailable', { latest: notice.latest, current: notice.current })}</span>
      <Link to="/admin/updates" className="text-accent hover:underline">
        {t('admin.updates.details')}
      </Link>
      <a href={notice.url} target="_blank" rel="noopener noreferrer" className="text-accent hover:underline">
        {t('admin.releaseNotes')}
      </a>
      <button type="button" className="text-muted hover:text-text" onClick={() => useRealtime.getState().dismissUpdate()}>
        {t('app.dismiss')}
      </button>
    </div>
  )
}

/** Shows unread mentions and direct messages in the browser tab and app badge. */
function useUnreadTitle() {
  const name = useRealtime((s) => s.server?.name) ?? 'Helium'
  const count = useRealtime((s) => {
    let n = 0
    for (const rs of Object.values(s.readStates)) n += rs.mention_count
    return n
  })
  useEffect(() => {
    document.title = count > 0 ? `(${count > 99 ? '99+' : count}) ${name}` : name
    if ('setAppBadge' in navigator) {
      const badge = count > 0 ? navigator.setAppBadge(count) : navigator.clearAppBadge()
      badge.catch(() => undefined)
    }
  }, [name, count])
  useEffect(
    () => () => {
      document.title = 'Helium'
      if ('clearAppBadge' in navigator) navigator.clearAppBadge().catch(() => undefined)
    },
    [],
  )
}

export function AppShell() {
  const { t } = useTranslation()
  const ready = useRealtime((s) => s.ready)
  const sidebarOpen = useUi((s) => s.sidebarOpen)
  const location = useLocation()
  useUnreadTitle()

  // Navigation closes the overlays on small screens.
  useEffect(() => {
    useUi.getState().setSidebarOpen(false)
    useUi.getState().setMembersOpen(false)
  }, [location.pathname])

  if (!ready) {
    return (
      <div className="flex h-full items-center justify-center text-muted">
        <Spinner label={t('connection.connecting')} />
        <span className="ml-3">{t('connection.connecting')}</span>
      </div>
    )
  }
  return (
    <div className="flex h-full">
      <div className={`fixed inset-y-0 left-0 z-30 md:static md:z-auto md:flex ${sidebarOpen ? 'flex' : 'hidden'}`}>
        <Sidebar />
      </div>
      {sidebarOpen && (
        <button type="button" aria-label={t('app.closeNavigation')} className="fixed inset-0 z-20 bg-black/50 md:hidden" onClick={() => useUi.getState().setSidebarOpen(false)} />
      )}
      <main className="flex min-w-0 flex-1 flex-col">
        <ConnectionBanner />
        <UpdateNotice />
        <CallLayer />
        <Outlet />
      </main>
      <MemberList />
      <GlobalModals />
      <SettingsDialog />
    </div>
  )
}

export function HomeView() {
  const { t } = useTranslation()
  const server = useRealtime((s) => s.server)
  return (
    <div className="flex flex-1 flex-col">
      <header className="flex h-12 shrink-0 items-center border-b border-border px-4 lg:hidden">
        <SidebarToggle />
        <MembersToggle className="ml-auto" />
      </header>
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
        <Icon name="home" size={40} className="text-faint" />
        <h1 className="text-xl font-semibold">{t('app.welcome', { server: server?.name ?? 'Helium' })}</h1>
        <p className="max-w-md text-sm text-muted">{server?.description || t('app.pickChannel')}</p>
      </div>
    </div>
  )
}

export function ChannelRoute() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const channel = useRealtime((s) => s.channels[id])
  if (!channel) {
    return (
      <div className="p-6">
        <Alert tone="info">{t('app.channelNotFound')}</Alert>
      </div>
    )
  }
  if (channel.kind === 'category') return <Navigate to="/" replace />
  if (channel.kind === 'voice') return <VoiceStage key={channel.id} channel={channel} />
  return (
    <ConversationView
      key={channel.id}
      conversation={{ kind: 'channel', id: channel.id }}
      title={`# ${channel.name}`}
      topic={channel.topic}
    />
  )
}

export function DmRoute() {
  const { t } = useTranslation()
  const { id = '' } = useParams()
  const dm = useRealtime((s) => s.dms[id])
  const user = useRealtime((s) => (dm ? s.users[dm.user_id] : undefined))
  const permissions = useRealtime((s) => s.permissions)
  const inCall = useCalls((s) => s.call !== null)
  if (!dm) {
    return (
      <div className="p-6">
        <Alert tone="info">{t('app.channelNotFound')}</Alert>
      </div>
    )
  }
  const canCall = hasPermission(permissions, Permission.P2PCalls) && !!user && user.presence !== 'offline' && !inCall
  const actions = canCall ? (
    <>
      <IconButton icon="phone" label={t('call.start')} onClick={() => void useCalls.getState().startCall(dm.user_id, false)} />
      <IconButton icon="camera" label={t('call.startVideo')} onClick={() => void useCalls.getState().startCall(dm.user_id, true)} />
    </>
  ) : null
  return (
    <ConversationView
      key={dm.id}
      conversation={{ kind: 'dm', id: dm.id }}
      title={displayName(user)}
      icon={<UserAvatar name={displayName(user)} url={user?.avatar_url} size={24} presence={user?.presence} />}
      actions={actions}
    />
  )
}
