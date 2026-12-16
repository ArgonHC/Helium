import { useTranslation } from 'react-i18next'
import { Navigate, Outlet, useParams } from 'react-router'
import { Permission, hasPermission } from '../../api/permissions'
import { Alert, Button, Spinner } from '../../components/ui'
import { useCalls } from '../../stores/calls'
import { displayName, useRealtime } from '../../stores/realtime'
import { CallLayer } from './CallLayer'
import { ConversationView } from './ConversationView'
import { Sidebar } from './Sidebar'
import { VoiceView } from './VoiceView'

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
    <div role="status" className="flex items-center justify-center gap-3 bg-accent/15 px-4 py-1.5 text-sm">
      <span>{t('admin.updateAvailable', { latest: notice.latest, current: notice.current })}</span>
      <a href={notice.url} target="_blank" rel="noopener noreferrer" className="text-accent hover:underline">
        {t('admin.releaseNotes')}
      </a>
      <button type="button" className="text-muted hover:text-text" onClick={() => useRealtime.getState().dismissUpdate()}>
        {t('app.dismiss')}
      </button>
    </div>
  )
}

export function AppShell() {
  const { t } = useTranslation()
  const ready = useRealtime((s) => s.ready)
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
      <Sidebar />
      <main className="flex min-w-0 flex-1 flex-col">
        <ConnectionBanner />
        <UpdateNotice />
        <CallLayer />
        <Outlet />
      </main>
    </div>
  )
}

export function HomeView() {
  const { t } = useTranslation()
  const server = useRealtime((s) => s.server)
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2 p-8 text-center">
      <h1 className="text-xl font-semibold">{t('app.welcome', { server: server?.name ?? 'Helium' })}</h1>
      <p className="max-w-md text-sm text-muted">{server?.description || t('app.pickChannel')}</p>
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
  if (channel.kind === 'voice') return <VoiceView key={channel.id} channel={channel} />
  return <ConversationView key={channel.id} conversation={{ kind: 'channel', id: channel.id }} title={`# ${channel.name}`} topic={channel.topic} />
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
  const canCall = hasPermission(permissions, Permission.P2PCalls) && user && user.presence !== 'offline' && !inCall
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {canCall && (
        <div className="flex justify-end gap-2 border-b border-border px-4 py-2">
          <Button variant="secondary" className="px-3 py-1 text-xs" onClick={() => void useCalls.getState().startCall(dm.user_id, false)}>
            {t('call.start')}
          </Button>
          <Button variant="secondary" className="px-3 py-1 text-xs" onClick={() => void useCalls.getState().startCall(dm.user_id, true)}>
            {t('call.startVideo')}
          </Button>
        </div>
      )}
      <ConversationView key={dm.id} conversation={{ kind: 'dm', id: dm.id }} title={displayName(user)} />
    </div>
  )
}
