// Home page: the server's banners, then an overview of the server with unread
// conversations, active voice channels, who is online, the most recent direct
// messages and the next events, plus entry points to the quick switcher and
// the keyboard shortcuts.

import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import type { UserView } from '../../api/types'
import { Icon, type IconName } from '../../components/icons'
import { MembersToggle } from '../../components/MembersToggle'
import { SidebarToggle } from '../../components/SidebarToggle'
import { ServerIcon } from '../../components/ServerIcon'
import { Badge, Button, Tag } from '../../components/ui'
import { useMenu } from '../../components/useMenu'
import { formatRelative } from '../../lib/format'
import { channelTree, channelVoiceStates, displayName, memberList, useRealtime, type ChannelNode } from '../../stores/realtime'
import { upcomingEvents, useEvents } from '../../stores/events'
import { useUi } from '../../stores/ui'
import { EventCard } from '../events/EventsView'
import { AppHint } from '../downloads/AppHint'
import { hostOf, useConnectedServers } from '../federation/servers'
import { KeyCombo } from '../../components/Kbd'
import { switcherItems } from '../switcher/search'
import { groupMembers } from '../users/members'
import { UserAvatar } from '../users/UserAvatar'
import { UserMenu } from '../users/UserMenu'
import { BannerSlider } from './BannerSlider'

const MAX_ONLINE = 12
const MAX_DMS = 5

export function HomeView() {
  const { t } = useTranslation()
  const server = useRealtime((s) => s.server)
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex h-12 shrink-0 items-center border-b border-border px-4 lg:hidden">
        <SidebarToggle />
        <MembersToggle className="ml-auto" />
      </header>
      <div className="flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-5xl flex-col gap-6 p-4 sm:p-8">
          <BannerSlider />
          <section className="flex flex-col items-center gap-4 text-center sm:flex-row sm:text-left">
            <ServerIcon size={72} className="drop-shadow-lg drop-shadow-accent/30" />
            <div className="min-w-0 flex-1">
              <h1 className="text-2xl font-semibold">{t('app.welcome', { server: server?.name ?? 'Helium' })}</h1>
              <p className="mt-1 text-sm text-muted">{server?.description || t('app.pickChannel')}</p>
            </div>
            <Button variant="secondary" className="shrink-0" onClick={() => useUi.getState().openModal({ kind: 'switcher' })}>
              <Icon name="search" size={16} />
              {t('switcher.open')}
              <span className="max-md:hidden">
                <KeyCombo keys={['mod', 'K']} />
              </span>
            </Button>
          </section>
          <AppHint />
          <div className="grid gap-4 md:grid-cols-2">
            <UnreadCard />
            <VoiceCard />
            <OnlineCard />
            <RecentDmsCard />
            <ConnectedServersCard />
            <EventsCard />
          </div>
          <p className="flex flex-wrap items-center justify-center gap-x-5 gap-y-2 text-xs text-muted max-md:hidden">
            <span className="inline-flex items-center gap-2">
              <KeyCombo keys={['alt', 'up']} /> <KeyCombo keys={['alt', 'down']} /> {t('home.tipChannels')}
            </span>
            <span className="inline-flex items-center gap-2">
              <KeyCombo keys={['alt', 'shift', 'down']} /> {t('home.tipUnread')}
            </span>
            <button type="button" className="inline-flex items-center gap-2 hover:text-text" onClick={() => useUi.getState().openModal({ kind: 'shortcuts' })}>
              <KeyCombo keys={['mod', '/']} /> {t('home.tipShortcuts')}
            </button>
          </p>
        </div>
      </div>
    </div>
  )
}

function Card({ title, icon, children }: { title: string; icon: IconName; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex min-w-0 flex-col rounded-xl border border-border bg-surface p-4">
      <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold">
        <Icon name={icon} size={16} className="text-faint" />
        {title}
      </h2>
      {children}
    </section>
  )
}

const MAX_EVENTS = 3

function EventsCard() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const events = useEvents((s) => s.events)
  const [now] = useState(() => Date.now())
  useEffect(() => {
    useEvents
      .getState()
      .load(new Date(now - 86_400_000), new Date(now + 90 * 86_400_000))
      .catch(() => undefined)
  }, [now])
  const next = upcomingEvents(events, now, MAX_EVENTS)
  return (
    <div className="md:col-span-2">
      <Card title={t('home.events')} icon="calendar">
        {next.length === 0 ? (
          <Empty>{t('events.none')}</Empty>
        ) : (
          <ul className="grid gap-2 sm:grid-cols-3">
            {next.map((e) => (
              <li key={e.id} className="min-w-0">
                <EventCard event={e} onOpen={() => navigate(`/events?event=${e.id}`)} />
              </li>
            ))}
          </ul>
        )}
        <Link to="/events" className="mt-2 self-start px-2 text-xs text-accent hover:underline">
          {t('home.allEvents')}
        </Link>
      </Card>
    </div>
  )
}

/** Servers this server is connected with (only shown when there are some). */
function ConnectedServersCard() {
  const { t } = useTranslation()
  const servers = useConnectedServers()
  const list = servers.data ?? []
  if (list.length === 0) return null
  return (
    <div className="md:col-span-2">
      <Card title={t('home.servers')} icon="globe">
        <ul className="grid gap-2 sm:grid-cols-2">
          {list.map((s) => {
            const online = s.reachable ? s.online_users : null
            return (
              <li key={s.id} className="flex min-w-0 items-center gap-3 rounded-lg border border-border px-3 py-2.5">
                <span className="relative flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-accent/15 text-accent">
                  <Icon name="globe" size={18} />
                  <span
                    aria-hidden="true"
                    className={`absolute -right-0.5 -bottom-0.5 h-3 w-3 rounded-full ring-2 ring-surface ${s.reachable ? 'bg-success' : 'bg-faint'}`}
                  />
                </span>
                <div className="min-w-0 flex-1">
                  <a
                    href={s.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    title={t('home.openServer', { name: s.name })}
                    className="flex min-w-0 items-center gap-1 text-sm font-medium hover:underline"
                  >
                    <span className="truncate">{s.name}</span>
                    <Icon name="external" size={12} className="shrink-0 text-faint" />
                  </a>
                  <p className="truncate text-xs text-muted">
                    {hostOf(s.url)}
                    {s.here_online > 0 && ` · ${t('home.serverHere', { count: s.here_online })}`}
                  </p>
                </div>
                <div className="flex shrink-0 flex-col items-end gap-1 text-xs">
                  {!s.reachable ? (
                    <span className="text-muted">{t('home.serverUnreachable')}</span>
                  ) : (
                    online !== null && <span className="font-medium text-success">{t('home.serverOnline', { count: online })}</span>
                  )}
                  <span title={t(`federation.directionHint.${s.trust}`, { name: s.name })}>
                    <Tag tone={s.trust === 'both' ? 'accent' : 'muted'}>{t(`federation.direction.${s.trust}`)}</Tag>
                  </span>
                </div>
              </li>
            )
          })}
        </ul>
      </Card>
    </div>
  )
}

function Empty({ children }: { children: ReactNode }) {
  return <p className="py-2 text-sm text-muted">{children}</p>
}

const ROW = 'flex items-center gap-3 rounded-md px-2 py-1.5 text-sm hover:bg-surface-2'

function UnreadCard() {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const dms = useRealtime((s) => s.dms)
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const readStates = useRealtime((s) => s.readStates)
  const selfId = useRealtime((s) => s.selfId)
  const unread = useMemo(
    () => switcherItems({ channels, dms, users, roles, readStates, selfId }).filter((i) => i.kind !== 'user' && (i.unread || i.mentions > 0)),
    [channels, dms, users, roles, readStates, selfId],
  )
  return (
    <Card title={t('home.unread')} icon="message">
      {unread.length === 0 ? (
        <Empty>{t('home.allRead')}</Empty>
      ) : (
        <ul className="flex flex-col gap-0.5">
          {unread.map((item) => {
            const user = item.userId ? users[item.userId] : undefined
            return (
              <li key={item.key}>
                <Link to={item.kind === 'dm' ? `/dms/${item.id}` : `/channels/${item.id}`} className={ROW}>
                  {item.kind === 'dm' ? (
                    <UserAvatar name={item.label} url={user?.avatar_url} size={24} presence={user?.presence} />
                  ) : (
                    <Icon name={item.channelKind === 'voice' ? 'volume' : 'hash'} className="text-faint" />
                  )}
                  <span className="min-w-0 flex-1 truncate font-semibold">{item.label}</span>
                  {item.mentions > 0 && <Badge count={item.mentions} label={t('channels.mentions', { count: item.mentions })} />}
                </Link>
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}

function VoiceCard() {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const voice = useRealtime((s) => s.voice)
  const users = useRealtime((s) => s.users)
  const rooms = useMemo(() => {
    const out: { id: string; name: string; userIds: string[] }[] = []
    const walk = (nodes: ChannelNode[]) => {
      for (const n of nodes) {
        if (n.channel.kind === 'voice') out.push({ id: n.channel.id, name: n.channel.name, userIds: channelVoiceStates(voice, n.channel.id).map((vs) => vs.user_id) })
        walk(n.children)
      }
    }
    walk(channelTree(channels))
    return out
  }, [channels, voice])
  const active = rooms.filter((r) => r.userIds.length > 0)
  const shown = active.length > 0 ? active : rooms
  return (
    <Card title={t('home.voice')} icon="volume">
      {active.length === 0 && <Empty>{t('home.voiceEmpty')}</Empty>}
      <ul className="flex flex-col gap-0.5">
        {shown.map((room) => (
          <li key={room.id}>
            <Link to={`/channels/${room.id}`} className={ROW}>
              <Icon name="volume" className="text-faint" />
              <span className="min-w-0 flex-1 truncate">{room.name}</span>
              {room.userIds.length > 0 && (
                <span className="flex shrink-0 -space-x-1.5" aria-label={t('voice.participants', { count: room.userIds.length })}>
                  {room.userIds.slice(0, 5).map((id) => (
                    <span key={id} className="rounded-full ring-2 ring-surface" title={displayName(users[id])}>
                      <UserAvatar name={displayName(users[id])} url={users[id]?.avatar_url} size={24} />
                    </span>
                  ))}
                  {room.userIds.length > 5 && <span className="pl-3 text-xs text-muted">+{room.userIds.length - 5}</span>}
                </span>
              )}
            </Link>
          </li>
        ))}
      </ul>
    </Card>
  )
}

function OnlineCard() {
  const { t } = useTranslation()
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const online = useMemo(
    () =>
      groupMembers(memberList(users), roles, '', '')
        .filter((g) => g.id !== 'offline')
        .flatMap((g) => g.members),
    [users, roles],
  )
  return (
    <Card title={t('home.online', { count: online.length })} icon="users">
      {online.length === 0 ? (
        <Empty>{t('home.onlineEmpty')}</Empty>
      ) : (
        <>
          <ul className="grid grid-cols-1 gap-0.5 sm:grid-cols-2">
            {online.slice(0, MAX_ONLINE).map((u) => (
              <Person key={u.id} user={u} />
            ))}
          </ul>
          {online.length > MAX_ONLINE && <p className="mt-2 px-2 text-xs text-muted">{t('home.moreOnline', { count: online.length - MAX_ONLINE })}</p>}
        </>
      )}
    </Card>
  )
}

function Person({ user }: { user: UserView }) {
  const { t } = useTranslation()
  const menu = useMenu()
  const [button, setButton] = useState<HTMLButtonElement | null>(null)
  const name = displayName(user)
  return (
    <li className="min-w-0">
      <button
        ref={setButton}
        type="button"
        onClick={(e) => menu.toggleFrom(e.currentTarget)}
        onContextMenu={menu.openAt}
        aria-label={t('users.actionsFor', { name })}
        aria-haspopup="menu"
        className={`${ROW} w-full text-left`}
      >
        <UserAvatar name={name} url={user.avatar_url} size={28} presence={user.presence} />
        <span className="min-w-0 flex-1">
          <span className="block truncate">{name}</span>
          {user.status_text && <span className="block truncate text-xs text-muted">{user.status_text}</span>}
        </span>
      </button>
      {menu.anchor && <UserMenu userId={user.id} anchor={menu.anchor} onClose={menu.close} ignore={button} />}
    </li>
  )
}

function RecentDmsCard() {
  const { t, i18n } = useTranslation()
  const dms = useRealtime((s) => s.dms)
  const users = useRealtime((s) => s.users)
  const [now] = useState(() => Date.now())
  const recent = useMemo(
    () =>
      Object.values(dms)
        .filter((d) => d.last_message_at)
        .sort((a, b) => (b.last_message_at ?? '').localeCompare(a.last_message_at ?? ''))
        .slice(0, MAX_DMS),
    [dms],
  )
  return (
    <Card title={t('home.recentDms')} icon="at">
      {recent.length === 0 ? (
        <Empty>{t('home.noDms')}</Empty>
      ) : (
        <ul className="flex flex-col gap-0.5">
          {recent.map((dm) => {
            const user = users[dm.user_id]
            return (
              <li key={dm.id}>
                <Link to={`/dms/${dm.id}`} className={ROW}>
                  <UserAvatar name={displayName(user)} url={user?.avatar_url} size={24} presence={user?.presence} />
                  <span className="min-w-0 flex-1 truncate">{displayName(user)}</span>
                  {dm.last_message_at && <span className="shrink-0 text-xs text-faint">{formatRelative(dm.last_message_at, now, i18n.language)}</span>}
                </Link>
              </li>
            )
          })}
        </ul>
      )}
    </Card>
  )
}
