// The thread of a message: the message, its replies (live) and a composer
// whose messages reply to it.

import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { listReplies, type Conversation } from '../../api/chat'
import { socket } from '../../api/socket'
import type { MentionInfo } from '../../components/Markdown'
import { Alert, Button, Spinner } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import type { LocalMessage } from '../../stores/messages'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { Composer } from './Composer'
import { buildRows } from './grouping'
import { MessageItem } from './MessageItem'
import { applyThreadEvent, type ThreadData } from './panels'
import { SidePanel } from './SidePanel'
import { useUploads } from './useUploads'

const PAGE = 100
const INPUT_ID = 'thread-composer'

export interface ThreadPanelProps {
  conversation: Conversation
  rootId: string
  canSend: boolean
  canAttach: boolean
  canManage: boolean
  canPin: boolean
  resolveMention: (userId: string) => MentionInfo | null
  /** Shows a message in the conversation history. */
  onJump: (id: string) => void
  onClose: () => void
}

export function ThreadPanel({ conversation, rootId, canSend, canAttach, canManage, canPin, resolveMention, onJump, onClose }: ThreadPanelProps) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const selfId = useRealtime((s) => s.selfId)
  const limits = useRealtime((s) => s.limits)
  const uploads = useUploads(limits)
  const [editing, setEditing] = useState<string | null>(null)
  const [loadingMore, setLoadingMore] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)
  const thread = useQuery({
    queryKey: ['thread', rootId],
    queryFn: async ({ signal }): Promise<ThreadData> => {
      const th = await listReplies(rootId, { limit: PAGE }, signal)
      return { ...th, hasMore: th.replies.length === PAGE, deleted: false }
    },
    staleTime: 0,
  })

  useEffect(() => {
    const update = (ev: Parameters<typeof applyThreadEvent>[1]) => qc.setQueryData<ThreadData>(['thread', rootId], (d) => d && applyThreadEvent(d, ev))
    const offs = [
      socket.events.on('message.created', (message) => update({ type: 'created', message })),
      socket.events.on('message.updated', (message) => update({ type: 'updated', message })),
      socket.events.on('message.deleted', (d) => update({ type: 'deleted', id: d.id })),
      socket.events.on('reaction.added', (event) => update({ type: 'reaction', event, added: true })),
      socket.events.on('reaction.removed', (event) => update({ type: 'reaction', event, added: false })),
      // Events may have been missed while disconnected.
      socket.events.on('ready', () => void qc.invalidateQueries({ queryKey: ['thread', rootId] })),
    ]
    return () => offs.forEach((off) => off())
  }, [rootId, qc])

  const data = thread.data
  const replyCount = data?.replies.length ?? 0
  useEffect(() => {
    const el = listRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [replyCount])

  const loadMore = async () => {
    const last = data?.replies[data.replies.length - 1]
    setLoadingMore(true)
    try {
      const th = await listReplies(rootId, { after: last?.id, limit: PAGE })
      qc.setQueryData<ThreadData>(['thread', rootId], (d) => {
        if (!d) return d
        const known = new Set(d.replies.map((r) => r.id))
        return { ...d, replies: [...d.replies, ...th.replies.filter((r) => !known.has(r.id))], hasMore: th.replies.length === PAGE }
      })
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setLoadingMore(false)
    }
  }

  const replies = useMemo(() => (data?.replies ?? []) as LocalMessage[], [data])
  const rows = useMemo(() => buildRows(replies, null, selfId, { thread: true }), [replies, selfId])
  const byId = useMemo(() => new Map(replies.map((m) => [m.id, m])), [replies])
  const lookup = useCallback((id: string) => (id === rootId ? (data?.message as LocalMessage | undefined) : byId.get(id)), [byId, data, rootId])
  const focusComposer = useCallback(() => document.getElementById(INPUT_ID)?.focus(), [])
  const onEdit = useCallback(
    (id: string | null) => {
      setEditing(id)
      if (id === null) focusComposer()
    },
    [focusComposer],
  )
  const editLast = () => {
    const last = [...replies].reverse().find((m) => m.author_id === selfId && m.kind === 'default')
    if (last) setEditing(last.id)
  }

  const root = data?.message as LocalMessage | undefined
  return (
    <SidePanel title={t('thread.title')} closeLabel={t('thread.close')} onClose={onClose} wide>
      <div ref={listRef} className="flex-1 overflow-y-auto pb-3" role="log" aria-label={t('thread.history')}>
        {thread.isPending && (
          <div className="flex justify-center p-4 text-muted">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {thread.isError && (
          <div className="p-3">
            <Alert>{apiErrorText(thread.error)}</Alert>
          </div>
        )}
        {root && (
          <>
            {data?.deleted ? (
              <p className="px-4 pt-3 text-sm text-muted italic">{t('thread.deleted')}</p>
            ) : (
              <MessageItem
                message={root}
                head
                conversation={conversation}
                lookup={lookup}
                resolveMention={resolveMention}
                canReply={canSend}
                canManage={canManage}
                canPin={canPin}
                editing={editing === root.id}
                highlighted={false}
                onReply={focusComposer}
                onEdit={onEdit}
                onJump={onJump}
                inThread
              />
            )}
            <div className="mx-4 mt-2 flex items-center gap-3 text-xs text-faint">
              <span>{t('thread.replies', { count: replies.length })}</span>
              <span className="h-px flex-1 bg-border" />
              <button type="button" className="hover:text-text hover:underline" onClick={() => onJump(rootId)}>
                {t('thread.showInChat')}
              </button>
            </div>
            {rows.map((row) =>
              row.type === 'message' ? (
                <MessageItem
                  key={row.key}
                  message={row.message}
                  head={row.head}
                  conversation={conversation}
                  lookup={lookup}
                  resolveMention={resolveMention}
                  canReply={canSend}
                  canManage={canManage}
                  canPin={canPin}
                  editing={editing === row.message.id}
                  highlighted={false}
                  onReply={focusComposer}
                  onEdit={onEdit}
                  onJump={onJump}
                  inThread
                />
              ) : null,
            )}
            {data?.hasMore && (
              <div className="flex justify-center p-2">
                <Button variant="secondary" busy={loadingMore} onClick={() => void loadMore()}>
                  {t('thread.more')}
                </Button>
              </div>
            )}
          </>
        )}
      </div>
      {root && !data?.deleted && canSend && (
        <Composer
          key={rootId}
          conversation={conversation}
          maxLength={limits?.max_message_length ?? 4000}
          placeholder={t('thread.placeholder')}
          uploads={uploads}
          canAttach={canAttach}
          replyTo={root}
          onCancelReply={() => undefined}
          onEditLast={editLast}
          thread
          inputId={INPUT_ID}
        />
      )}
    </SidePanel>
  )
}
