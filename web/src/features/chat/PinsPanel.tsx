// Pinned messages of a conversation, kept current through message events.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { conversationKey, listPins, type Conversation } from '../../api/chat'
import { socket } from '../../api/socket'
import type { MessageView } from '../../api/types'
import { Icon } from '../../components/icons'
import { Alert, Avatar, EmptyState, IconButton, Spinner } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { markdownToText } from '../../lib/markdown'
import { authorName, displayName, roleName, useRealtime } from '../../stores/realtime'
import { applyPinUpdate, messageConversationKey } from './panels'
import { togglePin } from './pinActions'
import { SidePanel } from './SidePanel'

export interface PinsPanelProps {
  conversation: Conversation
  canPin: boolean
  onJump: (id: string) => void
  onClose: () => void
}

export function PinsPanel({ conversation, canPin, onJump, onClose }: PinsPanelProps) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const key = conversationKey(conversation)
  const queryKey = ['pins', key]
  const pins = useQuery({ queryKey, queryFn: ({ signal }) => listPins(conversation, signal), staleTime: 0 })

  useEffect(() => {
    const queryKey = ['pins', key]
    const offs = [
      socket.events.on('message.updated', (m) => {
        if (messageConversationKey(m) === key) qc.setQueryData<MessageView[]>(queryKey, (list) => list && applyPinUpdate(list, m))
      }),
      socket.events.on('message.deleted', (d) => qc.setQueryData<MessageView[]>(queryKey, (list) => list?.filter((m) => m.id !== d.id))),
    ]
    return () => offs.forEach((off) => off())
  }, [key, qc])

  const items = pins.data ?? []
  return (
    <SidePanel title={t('pins.title')} closeLabel={t('pins.close')} onClose={onClose}>
      <div className="flex-1 overflow-y-auto p-2" aria-live="polite">
        {pins.isPending && (
          <div className="flex justify-center p-4 text-muted">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {pins.isError && <Alert>{apiErrorText(pins.error)}</Alert>}
        {pins.isSuccess && items.length === 0 && (
          <EmptyState icon="pin" title={t('pins.empty')}>
            {t(canPin ? 'pins.emptyHint' : 'pins.emptyHintReadOnly')}
          </EmptyState>
        )}
        <ol className="flex flex-col gap-1">
          {items.map((m) => {
            const a = m.author_id ? users[m.author_id] : undefined
            const name = authorName(m, users)
            const by = m.pinned_by ? users[m.pinned_by] : undefined
            const text = markdownToText(m.content, (id) => displayName(users[id]), (id) => roleName(roles[id]))
            return (
              <li key={m.id} className="group relative rounded-md hover:bg-surface-2">
                <button
                  type="button"
                  onClick={() => onJump(m.id)}
                  className="flex w-full gap-2 p-2 pr-9 text-left"
                  aria-label={t('pins.jump', { name })}
                >
                  <Avatar name={name} url={a?.avatar_url} size={28} />
                  <span className="min-w-0 flex-1">
                    <span className="flex items-baseline gap-2 text-xs">
                      <span className="font-medium text-text">{name}</span>
                      <span className="text-faint">{formatDateTime(m.created_at, i18n.language)}</span>
                    </span>
                    {text && <span className="line-clamp-4 text-sm">{text}</span>}
                    {m.attachments.length > 0 && (
                      <span className="flex items-center gap-1 text-xs text-muted">
                        <Icon name="paperclip" size={12} />
                        {t('pins.attachments', { count: m.attachments.length })}
                      </span>
                    )}
                    {by && m.pinned_at && (
                      <span className="mt-0.5 block text-[11px] text-faint">
                        {t('pins.pinnedBy', { name: displayName(by), date: formatDateTime(m.pinned_at, i18n.language) })}
                      </span>
                    )}
                  </span>
                </button>
                {canPin && (
                  <IconButton
                    icon="close"
                    size="sm"
                    label={t('pins.unpin')}
                    className="absolute top-1.5 right-1.5 opacity-0 group-focus-within:opacity-100 group-hover:opacity-100"
                    onClick={() => togglePin(m)}
                  />
                )}
              </li>
            )
          })}
        </ol>
      </div>
    </SidePanel>
  )
}
