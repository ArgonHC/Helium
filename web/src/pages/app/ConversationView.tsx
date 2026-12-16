import { useEffect, useLayoutEffect, useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import type { Conversation } from '../../api/chat'
import { conversationKey } from '../../api/chat'
import { Permission, hasPermission } from '../../api/permissions'
import { socket } from '../../api/socket'
import { Avatar, Button, Spinner } from '../../components/ui'
import { errorText } from '../../i18n'
import { useMessages, type LocalMessage } from '../../stores/messages'
import { displayName, useRealtime } from '../../stores/realtime'

const EMPTY: LocalMessage[] = []

/** Replaces <@id> mentions with the user's name for plain-text display. */
function useMentionText() {
  const users = useRealtime((s) => s.users)
  return (content: string) => content.replace(/<@([0-9a-fA-F-]{36})>/g, (_, id: string) => `@${displayName(users[id])}`)
}

export function ConversationView({ conversation, title, topic }: { conversation: Conversation; title: string; topic?: string | null }) {
  const { t } = useTranslation()
  const key = conversationKey(conversation)
  const thread = useMessages((s) => s.threads[key])
  const items = thread?.items ?? EMPTY
  const users = useRealtime((s) => s.users)
  const selfId = useRealtime((s) => s.selfId)
  const typing = useRealtime((s) => s.typing[key])
  const channel = useRealtime((s) => (conversation.kind === 'channel' ? s.channels[conversation.id] : undefined))
  const limits = useRealtime((s) => s.limits)
  const mentionText = useMentionText()
  const listRef = useRef<HTMLDivElement>(null)
  const stickToBottom = useRef(true)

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

  useLayoutEffect(() => {
    const el = listRef.current
    if (el && stickToBottom.current) el.scrollTop = el.scrollHeight
  }, [items.length, key])

  const onScroll = () => {
    const el = listRef.current
    if (!el) return
    stickToBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80
    if (el.scrollTop < 100 && thread?.hasMore && !thread.loading) {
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
    }
  }

  const canSend = conversation.kind === 'dm' || (channel ? hasPermission(channel.permissions, Permission.SendMessages) : false)
  const typers = Object.keys(typing ?? {}).filter((id) => id !== selfId)

  return (
    <section className="flex min-h-0 flex-1 flex-col" aria-label={title}>
      <header className="flex h-12 shrink-0 items-center gap-3 border-b border-border px-4">
        <h1 className="font-semibold">{title}</h1>
        {topic && <p className="truncate text-sm text-muted">{topic}</p>}
      </header>
      <div ref={listRef} onScroll={onScroll} className="flex-1 overflow-y-auto px-4 py-3" role="log" aria-live="polite">
        {thread?.loading && (
          <div className="flex justify-center py-2 text-muted">
            <Spinner small label={t('app.loading')} />
          </div>
        )}
        {thread?.error && <p className="py-2 text-center text-sm text-danger">{errorText(thread.error)}</p>}
        {thread?.loaded && !thread.hasMore && items.length === 0 && <p className="py-6 text-center text-sm text-muted">{t('chat.empty')}</p>}
        <ol className="flex flex-col gap-3">
          {items.map((m) => {
            const author = m.author_id ? users[m.author_id] : undefined
            return (
              <li key={m.id} className={`flex gap-3 ${m.sendState === 'sending' ? 'opacity-60' : ''}`} data-message-id={m.id}>
                <Avatar name={displayName(author)} url={author?.avatar_url} size={36} />
                <div className="min-w-0 flex-1">
                  <p className="flex items-baseline gap-2">
                    <span className="font-medium">{m.kind === 'default' ? displayName(author) : t('chat.system')}</span>
                    <time className="text-xs text-faint" dateTime={m.created_at}>
                      {new Date(m.created_at).toLocaleString()}
                    </time>
                    {m.edited_at && <span className="text-xs text-faint">{t('chat.edited')}</span>}
                  </p>
                  <p className="break-words whitespace-pre-wrap text-sm">{m.kind === 'call' ? t('chat.callNotice') : mentionText(m.content)}</p>
                  {m.attachments.length > 0 && (
                    <ul className="mt-1 flex flex-col gap-1">
                      {m.attachments.map((a) => (
                        <li key={a.id}>
                          <a href={a.url} target="_blank" rel="noopener noreferrer" className="text-sm text-accent hover:underline">
                            {a.name}
                          </a>
                        </li>
                      ))}
                    </ul>
                  )}
                  {m.sendState === 'failed' && (
                    <p className="mt-1 flex gap-3 text-xs text-danger">
                      {errorText(m.sendError)}
                      <button type="button" className="underline" onClick={() => void useMessages.getState().retry(conversation, m.id)}>
                        {t('chat.retry')}
                      </button>
                      <button type="button" className="underline" onClick={() => useMessages.getState().discard(conversation, m.id)}>
                        {t('chat.discard')}
                      </button>
                    </p>
                  )}
                </div>
              </li>
            )
          })}
        </ol>
      </div>
      <p className="h-5 px-4 text-xs text-muted" aria-live="polite">
        {typers.length > 0 && t('chat.typing', { count: typers.length, names: typers.map((id) => displayName(users[id])).join(', ') })}
      </p>
      {canSend ? (
        <Composer conversation={conversation} maxLength={limits?.max_message_length ?? 4000} placeholder={t('chat.placeholder', { name: title })} />
      ) : (
        <p className="border-t border-border px-4 py-3 text-sm text-muted">{t('chat.readOnly')}</p>
      )}
    </section>
  )
}

function Composer({ conversation, maxLength, placeholder }: { conversation: Conversation; maxLength: number; placeholder: string }) {
  const { t } = useTranslation()
  const [text, setText] = useState('')
  const lastTyping = useRef(0)

  const send = async (e?: FormEvent) => {
    e?.preventDefault()
    const content = text.trim()
    if (!content) return
    setText('')
    await useMessages.getState().send(conversation, content)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      void send()
    }
  }

  const onChange = (value: string) => {
    setText(value)
    const now = Date.now()
    if (value && now - lastTyping.current > 3000) {
      lastTyping.current = now
      socket.send('typing', conversation.kind === 'channel' ? { channel_id: conversation.id } : { dm_id: conversation.id })
    }
  }

  return (
    <form onSubmit={send} className="flex items-end gap-2 border-t border-border px-4 py-3">
      <label className="sr-only" htmlFor="composer">
        {t('chat.message')}
      </label>
      <textarea
        id="composer"
        rows={1}
        value={text}
        maxLength={maxLength}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={onKeyDown}
        placeholder={placeholder}
        className="max-h-40 min-h-10 flex-1 resize-none rounded-md border border-border bg-surface-2 px-3 py-2 text-sm focus:border-accent focus:outline-none"
      />
      <Button type="submit" disabled={!text.trim()}>
        {t('chat.send')}
      </Button>
    </form>
  )
}
