// A text channel or direct message: header, message history with grouping,
// unread divider, jump to messages, side panels (search, pins, media,
// threads), member list, typing indicator, read receipts, file drop zone and
// the composer.

import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type DragEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { conversationKey, type Conversation } from '../../api/chat'
import { Permission, hasPermission } from '../../api/permissions'
import { Icon } from '../../components/icons'
import type { MentionInfo } from '../../components/Markdown'
import { MembersToggle } from '../../components/MembersToggle'
import { SidebarToggle } from '../../components/SidebarToggle'
import { IconButton, Spinner } from '../../components/ui'
import { apiErrorText, errorText } from '../../i18n'
import { formatDateTime, formatDay } from '../../lib/format'
import { useMessages, type LocalMessage } from '../../stores/messages'
import { displayName, timeoutEnd, useRealtime } from '../../stores/realtime'
import { useSession } from '../../stores/session'
import { toast } from '../../stores/toasts'
import { PNP_APP } from '../apps/pnp/rules'
import { SecretRollTray } from '../apps/pnp/SecretRolls'
import { TablePanel } from '../apps/pnp/TablePanel'
import { sharedWritable } from '../federation/shared'
import { SharedChannelTag } from '../federation/SharedChannel'
import { Composer } from './Composer'
import { buildRows, seenMessageId } from './grouping'
import { MediaPanel } from './MediaPanel'
import { MessageItem } from './MessageItem'
import { NotificationButton } from '../notifications/NotificationMenu'
import type { PanelState } from './panels'
import { PinsPanel } from './PinsPanel'
import { SearchPanel } from './SearchPanel'
import { ThreadPanel } from './ThreadPanel'
import { useUploads } from './useUploads'

const EMPTY: LocalMessage[] = []

export interface ConversationViewProps {
  conversation: Conversation
  title: string
  topic?: string | null
  icon?: ReactNode
  /** Extra header buttons (e.g. calls in direct messages). */
  actions?: ReactNode
}

export function ConversationView({ conversation, title, topic, icon, actions }: ConversationViewProps) {
  const { t, i18n } = useTranslation()
  const key = conversationKey(conversation)
  const thread = useMessages((s) => s.threads[key])
  const items = thread?.items ?? EMPTY
  const users = useRealtime((s) => s.users)
  const selfId = useRealtime((s) => s.selfId)
  const selfTimeout = useRealtime((s) => (s.selfId ? s.users[s.selfId]?.timeout_until : null))
  const typing = useRealtime((s) => s.typing[key])
  const channel = useRealtime((s) => (conversation.kind === 'channel' ? s.channels[conversation.id] : undefined))
  const basePerms = useRealtime((s) => s.permissions)
  const limits = useRealtime((s) => s.limits)
  const [params, setParams] = useSearchParams()
  const [panel, setPanel] = useState<PanelState | null>(null)
  const dm = useRealtime((s) => (conversation.kind === 'dm' ? s.dms[conversation.id] : undefined))
  const readReceipts = useSession((s) => s.user?.read_receipts ?? false)
  const [replyTo, setReplyTo] = useState<LocalMessage | null>(null)
  const [editing, setEditing] = useState<string | null>(null)
  const [highlight, setHighlight] = useState<string | null>(null)
  const [dropping, setDropping] = useState(false)
  // The divider marks what was unread when the conversation was opened.
  const [lastRead] = useState(() => {
    const rs = useRealtime.getState().readStates[key]
    return rs && rs.unread_count > 0 ? rs.last_read_message_id : null
  })
  const uploads = useUploads(limits)
  const listRef = useRef<HTMLDivElement>(null)
  const stickToBottom = useRef(true)

  const perms = conversation.kind === 'channel' ? (channel?.permissions ?? 0) : basePerms
  const timedOut = timeoutEnd({ timeout_until: selfTimeout })
  // Copies of another server's channel: only this server's own members write
  // here, and only while the owning server still shares the channel.
  const selfHome = useRealtime((s) => (s.selfId ? (s.users[s.selfId]?.home_server_id ?? null) : null))
  const sharedNotice = !channel?.federation?.host
    ? null
    : !sharedWritable(channel)
      ? t('federation.shared.unavailable', { name: channel.federation.host.name })
      : selfHome
        ? t('federation.shared.homeOnly', { name: channel.federation.host.name })
        : null
  const canSend = !timedOut && !sharedNotice && (conversation.kind === 'dm' || hasPermission(perms, Permission.SendMessages))
  const canAttach = canSend && hasPermission(perms, Permission.AttachFiles) && !!limits?.uploads_enabled
  const canManage = conversation.kind === 'channel' && hasPermission(perms, Permission.ManageMessages)
  const canPin = conversation.kind === 'dm' || canManage
  // Pen & Paper tables live in this server's own text channels.
  const pnpOn = useRealtime((s) => !!s.apps[PNP_APP])
  const tableAvailable = pnpOn && conversation.kind === 'channel' && !channel?.federation?.host && hasPermission(perms, Permission.SendMessages)

  useEffect(() => {
    void useMessages.getState().load(conversation)
    useMessages.getState().setFocused(conversation)
    return () => useMessages.getState().setFocused(null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])

  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === 'visible') useMessages.getState().ack(conversation)
    }
    document.addEventListener('visibilitychange', onVisible)
    return () => document.removeEventListener('visibilitychange', onVisible)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])

  // ?message=<id> (search results, links, replies) jumps to a message.
  const target = params.get('message')
  useEffect(() => {
    if (!target) return
    let cancelled = false
    useMessages
      .getState()
      .jumpTo(conversation, target)
      .then(() => {
        if (cancelled) return
        stickToBottom.current = false
        setHighlight(target)
        setParams(
          (p) => {
            p.delete('message')
            return p
          },
          { replace: true },
        )
      })
      .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
    return () => {
      cancelled = true
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [target, key])

  useLayoutEffect(() => {
    if (!highlight) return
    const el = listRef.current?.querySelector(`[data-message-id="${CSS.escape(highlight)}"]`)
    el?.scrollIntoView({ block: 'center' })
    const timer = setTimeout(() => setHighlight(null), 3000)
    return () => clearTimeout(timer)
  }, [highlight, items.length])

  useLayoutEffect(() => {
    const el = listRef.current
    if (el && stickToBottom.current && !highlight) el.scrollTop = el.scrollHeight
  }, [items.length, key, highlight])

  const onScroll = () => {
    const el = listRef.current
    if (!el || !thread) return
    const fromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
    stickToBottom.current = fromBottom < 80 && !thread.hasNewer
    if (el.scrollTop < 200 && thread.hasMore && !thread.loading) {
      const before = el.scrollHeight
      void useMessages
        .getState()
        .loadOlder(conversation)
        .then(() => {
          // Keep the visible message in place after older ones were prepended.
          requestAnimationFrame(() => {
            if (listRef.current) listRef.current.scrollTop += listRef.current.scrollHeight - before
          })
        })
    } else if (fromBottom < 200 && thread.hasNewer && !thread.loading) {
      void useMessages.getState().loadNewer(conversation)
    }
  }

  const jumpToPresent = () => {
    stickToBottom.current = true
    void useMessages.getState().jumpToPresent(conversation)
  }

  const byId = useMemo(() => new Map(items.map((m) => [m.id, m])), [items])
  const lookup = useCallback((id: string) => byId.get(id), [byId])
  const resolveMention = useCallback(
    (id: string): MentionInfo | null => {
      const u = users[id]
      return u ? { name: displayName(u), self: id === selfId } : null
    },
    [users, selfId],
  )
  const onJump = useCallback(
    (id: string) => {
      if (byId.has(id)) setHighlight(id)
      else setParams({ message: id })
    },
    [byId, setParams],
  )
  const onReply = useCallback((m: LocalMessage) => {
    setReplyTo(m)
    document.getElementById('composer')?.focus()
  }, [])
  const onEdit = useCallback((id: string | null) => {
    setEditing(id)
    if (id === null) document.getElementById('composer')?.focus()
  }, [])
  const editLast = () => {
    const last = [...items].reverse().find((m) => m.author_id === selfId && !m.sendState && m.kind === 'default' && !m.app)
    if (last) setEditing(last.id)
  }

  const onOpenThread = useCallback((id: string) => setPanel({ kind: 'thread', id }), [])
  const togglePanel = (kind: 'search' | 'pins' | 'media' | 'table') => setPanel((p) => (p?.kind === kind ? null : { kind }))
  const closePanel = useCallback(() => setPanel(null), [])

  const rows = useMemo(() => buildRows(items, lastRead, selfId), [items, lastRead, selfId])
  const seenId = readReceipts ? seenMessageId(items, selfId, dm?.peer_last_read_message_id) : null
  const typers = Object.keys(typing ?? {}).filter((id) => id !== selfId)

  const onDragOver = (e: DragEvent<HTMLElement>) => {
    if (!canAttach || !e.dataTransfer.types.includes('Files')) return
    e.preventDefault()
    e.dataTransfer.dropEffect = 'copy'
    if (!dropping) setDropping(true)
  }
  const onDrop = (e: DragEvent<HTMLElement>) => {
    setDropping(false)
    if (!canAttach || e.dataTransfer.files.length === 0) return
    e.preventDefault()
    const err = uploads.add(e.dataTransfer.files)
    if (err) toast(err, 'error', { max: limits?.max_attachments ?? 0 })
  }

  return (
    <section className="flex min-h-0 min-w-0 flex-1 flex-col" aria-label={title}>
      <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border px-4">
        <SidebarToggle />
        {icon}
        <h1 className="truncate font-semibold">{title}</h1>
        <SharedChannelTag channel={channel} />
        {topic && <p className="hidden min-w-0 truncate border-l border-border pl-3 text-sm text-muted lg:block">{topic}</p>}
        <div className="ml-auto flex items-center gap-1">
          {actions}
          {tableAvailable && <IconButton icon="dice" label={t('apps.pnp.table')} pressed={panel?.kind === 'table'} onClick={() => togglePanel('table')} />}
          <NotificationButton conversation={conversation} name={title} />
          <IconButton icon="pin" label={t('pins.title')} pressed={panel?.kind === 'pins'} onClick={() => togglePanel('pins')} />
          <IconButton icon="image" label={t('gallery.title')} pressed={panel?.kind === 'media'} onClick={() => togglePanel('media')} />
          <IconButton icon="search" label={t('search.title')} pressed={panel?.kind === 'search'} onClick={() => togglePanel('search')} />
          <MembersToggle />
        </div>
      </header>
      <div className="flex min-h-0 flex-1">
        <div className="relative flex min-w-0 flex-1 flex-col" onDragOver={onDragOver} onDragLeave={() => setDropping(false)} onDrop={onDrop}>
          <div ref={listRef} onScroll={onScroll} className="flex-1 overflow-y-auto py-3" role="log" aria-live="polite" aria-label={t('chat.history')}>
            {thread?.loading && (
              <div className="flex justify-center py-2 text-muted">
                <Spinner small label={t('app.loading')} />
              </div>
            )}
            {thread?.error && <p className="py-2 text-center text-sm text-danger">{errorText(thread.error)}</p>}
            {thread?.loaded && !thread.hasMore && (
              <div className="px-4 pt-6 pb-2">
                <p className="text-2xl font-bold">{title}</p>
                <p className="text-sm text-muted">{items.length === 0 ? t('chat.empty') : t('chat.beginning')}</p>
              </div>
            )}
            {rows.map((row) => {
              if (row.type === 'day') {
                return (
                  <div key={row.key} role="separator" className="mx-4 my-3 flex items-center gap-3 text-xs text-faint">
                    <span className="h-px flex-1 bg-border" />
                    {formatDay(row.date, i18n.language)}
                    <span className="h-px flex-1 bg-border" />
                  </div>
                )
              }
              if (row.type === 'unread') {
                return (
                  <div key={row.key} role="separator" className="mx-4 my-2 flex items-center gap-3 text-xs font-semibold text-danger">
                    <span className="h-px flex-1 bg-danger/60" />
                    {t('chat.newMessages')}
                  </div>
                )
              }
              return (
                <Fragment key={row.key}>
                  <MessageItem
                    message={row.message}
                    head={row.head}
                    conversation={conversation}
                    lookup={lookup}
                    resolveMention={resolveMention}
                    canReply={canSend}
                    canManage={canManage}
                    canPin={canPin}
                    editing={editing === row.message.id}
                    highlighted={highlight === row.message.id}
                    onReply={onReply}
                    onEdit={onEdit}
                    onJump={onJump}
                    onOpenThread={onOpenThread}
                  />
                  {row.message.id === seenId && (
                    <p className="flex items-center justify-end gap-1 px-4 text-[11px] text-faint">
                      <Icon name="check" size={12} />
                      {t('chat.seen')}
                    </p>
                  )}
                </Fragment>
              )
            })}
          </div>
          {thread?.hasNewer && (
            <button
              type="button"
              onClick={jumpToPresent}
              className="absolute bottom-24 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-full bg-accent px-4 py-1.5 text-sm font-medium text-white shadow-lg hover:bg-accent-strong"
            >
              <Icon name="arrowDown" size={14} />
              {t('chat.jumpToPresent')}
            </button>
          )}
          <p className="h-5 truncate px-4 text-xs text-muted" aria-live="polite">
            {typers.length > 0 && t('chat.typing', { count: typers.length, names: typers.map((id) => displayName(users[id])).join(', ') })}
          </p>
          {tableAvailable && <SecretRollTray channelId={conversation.id} />}
          {canSend ? (
            <Composer
              key={key}
              conversation={conversation}
              maxLength={limits?.max_message_length ?? 4000}
              placeholder={t('chat.placeholder', { name: title })}
              uploads={uploads}
              canAttach={canAttach}
              replyTo={replyTo}
              onCancelReply={() => setReplyTo(null)}
              onEditLast={editLast}
            />
          ) : sharedNotice ? (
            <p className="flex min-h-footer items-center gap-2 border-t border-border px-4 py-3 text-sm text-muted">
              <Icon name="globe" size={16} className="shrink-0" />
              {sharedNotice}
            </p>
          ) : timedOut ? (
            <p className="flex min-h-footer items-center gap-2 border-t border-border px-4 py-3 text-sm text-warning">
              <Icon name="hourglass" size={16} />
              {t('chat.timedOut', { until: formatDateTime(timedOut.toISOString(), i18n.language) })}
            </p>
          ) : (
            <p className="flex min-h-footer items-center border-t border-border px-4 py-3 text-sm text-muted">{t('chat.readOnly')}</p>
          )}
          {dropping && (
            <div className="pointer-events-none absolute inset-2 flex items-center justify-center rounded-xl border-2 border-dashed border-accent bg-bg/80 text-lg font-medium">
              <Icon name="upload" size={24} className="mr-2" />
              {t('chat.dropFiles', { name: title })}
            </div>
          )}
        </div>
        {panel?.kind === 'search' && <SearchPanel channelId={conversation.kind === 'channel' ? conversation.id : undefined} onClose={closePanel} />}
        {panel?.kind === 'pins' && <PinsPanel conversation={conversation} canPin={canPin} onJump={onJump} onClose={closePanel} />}
        {panel?.kind === 'media' && <MediaPanel conversation={conversation} onJump={onJump} onClose={closePanel} />}
        {panel?.kind === 'table' && tableAvailable && <TablePanel key={conversation.id} conversation={conversation} onClose={closePanel} />}
        {panel?.kind === 'thread' && (
          <ThreadPanel
            key={panel.id}
            conversation={conversation}
            rootId={panel.id}
            canSend={canSend}
            canAttach={canAttach}
            canManage={canManage}
            canPin={canPin}
            resolveMention={resolveMention}
            onJump={onJump}
            onClose={closePanel}
          />
        )}
      </div>
    </section>
  )
}
