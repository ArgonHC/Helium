// One chat message: author, time, reply preview, pin marker, Markdown
// content, attachments, link previews, reactions, thread link, inline editing
// and the hover toolbar.

import { useQuery } from '@tanstack/react-query'
import { memo, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { getMessage, type Conversation } from '../../api/chat'
import { ConfirmDialog } from '../../components/Dialog'
import { Icon } from '../../components/icons'
import { Markdown, type MentionInfo } from '../../components/Markdown'
import { Menu, MenuItem } from '../../components/Menu'
import { Avatar, BotTag, IconButton } from '../../components/ui'
import { HomeServerTag } from '../federation/HomeServerTag'
import { useMenu, type MenuAnchor } from '../../components/useMenu'
import { apiErrorText, errorText } from '../../i18n'
import { formatDateTime, formatTime } from '../../lib/format'
import { markdownToText } from '../../lib/markdown'
import { useMessages, type LocalMessage } from '../../stores/messages'
import { mentionsUser } from '../../lib/mentions'
import { authorName, displayName, roleName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { emojiByName, emojiLabel, encodeCustomEmojis, knownTokens } from '../emoji/custom'
import { EmojiGlyph } from '../emoji/EmojiGlyph'
import { EmojiPicker } from '../emoji/EmojiPicker'
import { DEFAULT_RECENT, useEmojiPrefs } from '../emoji/store'
import { UserMenu } from '../users/UserMenu'
import { PNP_APP } from '../apps/pnp/rules'
import { asRoll } from '../apps/pnp/roll'
import { RollCard } from '../apps/pnp/RollCard'
import { Attachments, Embeds } from './Attachments'
import { togglePin } from './pinActions'
import { toggleReaction } from './reactionActions'
import { Reactions } from './Reactions'

export interface MessageItemProps {
  message: LocalMessage
  head: boolean
  conversation: Conversation
  /** Older messages of the thread, to resolve reply previews without a request. */
  lookup: (id: string) => LocalMessage | undefined
  resolveMention: (userId: string) => MentionInfo | null
  canReply: boolean
  canManage: boolean
  /** Pinning needs MANAGE_MESSAGES in channels; DM participants can always pin. */
  canPin: boolean
  editing: boolean
  highlighted: boolean
  onReply: (m: LocalMessage) => void
  onEdit: (id: string | null) => void
  onJump: (id: string) => void
  /** Opens the thread of a message (not set inside the thread panel). */
  onOpenThread?: (id: string) => void
  /** Shown in the thread panel: no reply preview or thread link. */
  inThread?: boolean
}

export const MessageItem = memo(function MessageItem({
  message: m,
  head,
  conversation,
  lookup,
  resolveMention,
  canReply,
  canManage,
  canPin,
  editing,
  highlighted,
  onReply,
  onEdit,
  onJump,
  onOpenThread,
  inThread = false,
}: MessageItemProps) {
  const { t, i18n } = useTranslation()
  const author = useRealtime((s) => (m.author_id ? s.users[m.author_id] : undefined))
  const selfId = useRealtime((s) => s.selfId)
  const emojis = useRealtime((s) => s.emojis)
  const userMenu = useMenu()
  const moreMenu = useMenu()
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [mention, setMention] = useState<{ userId: string; anchor: MenuAnchor } | null>(null)
  const [picker, setPicker] = useState<HTMLElement | null>(null)
  const own = m.author_id !== null && m.author_id === selfId
  const local = !!m.sendState
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const name = m.kind === 'default' ? authorName(m, users) : t('chat.system')
  const mentioned = !own && (m.mentions_everyone || mentionsUser(m, selfId, selfId ? users[selfId]?.role_ids : undefined))
  // Dice rolls of the Pen & Paper app: drawn from their data, never edited.
  const roll = m.app?.id === PNP_APP ? asRoll(m.app.data) : null

  const remove = async () => {
    await useMessages.getState().remove(m.id)
  }

  const copy = (text: string) => {
    void navigator.clipboard?.writeText(text).then(() => toast('ui.copied', 'success'))
  }

  /** Adds a reaction; picking one that is already there keeps it. */
  const react = (emoji: string) => {
    if (selfId && m.reactions.some((r) => r.emoji === emoji && r.user_ids.includes(selfId))) return
    useEmojiPrefs.getState().used(emoji)
    toggleReaction(m, emoji)
  }

  const link = `${window.location.origin}/${conversation.kind === 'channel' ? 'channels' : 'dms'}/${conversation.id}?message=${m.id}`

  return (
    <div
      data-message-id={m.id}
      className={`group relative flex gap-3 px-4 ${head ? 'mt-3 pt-0.5' : ''} py-0.5 ${local && m.sendState === 'sending' ? 'opacity-60' : ''} ${highlighted ? 'bg-accent/15' : mentioned ? 'border-l-2 border-warning bg-warning/10' : 'hover:bg-surface-2/70'}`}
    >
      <div className="w-10 shrink-0">
        {head ? (
          m.kind === 'default' && m.author_id ? (
            <button type="button" onClick={(e) => userMenu.openFrom(e.currentTarget)} aria-label={t('users.actionsFor', { name })} className="rounded-full">
              <Avatar name={name} url={author?.avatar_url} size={40} />
            </button>
          ) : m.kind === 'default' && m.webhook_id ? (
            <Avatar name={name} size={40} />
          ) : (
            <span className="flex h-10 w-10 items-center justify-center rounded-full bg-surface-3 text-muted">
              <Icon name={m.kind === 'call' ? 'phone' : 'info'} size={18} />
            </span>
          )
        ) : (
          <time dateTime={m.created_at} title={formatDateTime(m.created_at, i18n.language)} className="hidden pt-1 text-right text-[10px] text-faint group-hover:block">
            {formatTime(m.created_at, i18n.language)}
          </time>
        )}
      </div>
      <div className="min-w-0 flex-1">
        {m.reply_to_id && !inThread && <ReplyPreview id={m.reply_to_id} lookup={lookup} onJump={onJump} />}
        {m.pinned_at && !head && <PinMarker />}
        {head && (
          <p className="flex flex-wrap items-baseline gap-x-2">
            {m.kind === 'default' && m.author_id ? (
              <button type="button" className="font-medium hover:underline" onClick={(e) => userMenu.openFrom(e.currentTarget)} onContextMenu={userMenu.openAt}>
                {name}
              </button>
            ) : (
              <span className="font-medium">{name}</span>
            )}
            {author?.is_guest && <span className="rounded bg-warning/20 px-1 text-[10px] font-semibold text-warning uppercase">{t('users.guest')}</span>}
            {(author?.is_bot || m.webhook_id) && <BotTag />}
            {author?.home_server_id && <HomeServerTag serverId={author.home_server_id} compact />}
            <time className="text-xs text-faint" dateTime={m.created_at} title={formatDateTime(m.created_at, i18n.language)}>
              {formatDateTime(m.created_at, i18n.language)}
            </time>
            {m.pinned_at && <PinMarker />}
          </p>
        )}
        {editing ? (
          <EditBox message={m} onDone={() => onEdit(null)} />
        ) : m.kind === 'call' ? (
          <p className="text-sm text-muted italic">{t('chat.callNotice')}</p>
        ) : m.kind === 'system' ? (
          <p className="text-sm text-muted italic">{m.content}</p>
        ) : roll ? (
          <RollCard roll={roll} />
        ) : (
          m.content && (
            <div className="text-sm leading-relaxed">
              <Markdown
                source={m.content}
                resolveMention={resolveMention}
                resolveEmoji={(id) => emojis[id]}
                onMentionClick={(userId, el) => setMention({ userId, anchor: { rect: el.getBoundingClientRect() } })}
              />
              {m.edited_at && (
                <span className="text-[10px] text-faint" title={formatDateTime(m.edited_at, i18n.language)}>
                  {t('chat.edited')}
                </span>
              )}
            </div>
          )
        )}
        {m.attachments.length > 0 && <Attachments items={m.attachments} />}
        {m.embeds.length > 0 && <Embeds items={m.embeds} />}
        {!local && <Reactions message={m} canReact={canReply} onAdd={setPicker} />}
        {!inThread && onOpenThread && m.reply_count > 0 && (
          <button
            type="button"
            onClick={() => onOpenThread(m.id)}
            className="mt-1 flex items-center gap-1.5 rounded-md text-xs font-medium text-accent hover:underline"
          >
            <Icon name="thread" size={14} />
            {t('thread.replies', { count: m.reply_count })}
          </button>
        )}
        {m.sendState === 'failed' && (
          <p className="mt-1 flex flex-wrap gap-3 text-xs text-danger" role="alert">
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
      {!local && !editing && m.kind === 'default' && (
        <div
          role="toolbar"
          aria-label={t('chat.messageActions')}
          className={`absolute -top-3 right-4 flex rounded-md border border-border bg-surface shadow-sm ${moreMenu.anchor || picker ? 'flex' : 'hidden group-hover:flex group-focus-within:flex'}`}
        >
          {canReply && <QuickReactions onReact={react} />}
          {canReply && <IconButton icon="smile" size="sm" label={t('reactions.add')} onClick={(e) => setPicker(picker ? null : e.currentTarget)} />}
          {canReply && <IconButton icon="reply" size="sm" label={t('chat.reply')} onClick={() => onReply(m)} />}
          {own && !m.app && <IconButton icon="edit" size="sm" label={t('chat.edit')} onClick={() => onEdit(m.id)} />}
          {(own || canManage) && (
            <IconButton
              icon="trash"
              size="sm"
              label={t('chat.delete')}
              onClick={(e) => {
                if (e.shiftKey) remove().catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
                else setConfirmDelete(true)
              }}
            />
          )}
          <IconButton icon="more" size="sm" label={t('chat.more')} onClick={(e) => moreMenu.toggleFrom(e.currentTarget)} />
        </div>
      )}
      {moreMenu.anchor && (
        <Menu anchor={moreMenu.anchor} onClose={moreMenu.close} label={t('chat.messageActions')}>
          {!inThread && onOpenThread && <MenuItem icon="thread" label={t('thread.open')} onSelect={() => onOpenThread(m.id)} />}
          {canPin && <MenuItem icon="pin" label={t(m.pinned_at ? 'pins.unpin' : 'pins.pin')} onSelect={() => togglePin(m)} />}
          <MenuItem icon="copy" label={t('chat.copyText')} onSelect={() => copy(m.content)} />
          <MenuItem icon="external" label={t('chat.copyLink')} onSelect={() => copy(link)} />
          <MenuItem icon="hash" label={t('chat.copyId')} onSelect={() => copy(m.id)} />
        </Menu>
      )}
      {picker && (
        <EmojiPicker
          anchor={picker}
          label={t('reactions.add')}
          onSelect={(emoji, keepOpen) => {
            react(emoji)
            if (!keepOpen) setPicker(null)
          }}
          onClose={() => setPicker(null)}
        />
      )}
      {userMenu.anchor && m.author_id && <UserMenu userId={m.author_id} anchor={userMenu.anchor} onClose={userMenu.close} />}
      {mention && <UserMenu userId={mention.userId} anchor={mention.anchor} onClose={() => setMention(null)} />}
      {confirmDelete && (
        <ConfirmDialog
          title={t('chat.deleteTitle')}
          message={
            <>
              <span className="block">{t('chat.deleteText')}</span>
              <span className="mt-2 block rounded bg-surface-2 p-2 text-text">{markdownToText(m.content, (id) => resolveMention(id)?.name ?? id, (id) => roleName(roles[id])).slice(0, 300)}</span>
              <span className="mt-2 block text-xs">{t('chat.deleteShift')}</span>
            </>
          }
          confirmLabel={t('chat.delete')}
          onConfirm={remove}
          onClose={() => setConfirmDelete(false)}
        />
      )}
    </div>
  )
})

function PinMarker() {
  const { t } = useTranslation()
  return (
    <span className="inline-flex items-center gap-1 text-[11px] text-faint">
      <Icon name="pin" size={11} />
      {t('pins.pinned')}
    </span>
  )
}

/** The three most recently used emojis as one-click reactions. */
function QuickReactions({ onReact }: { onReact: (emoji: string) => void }) {
  const { t } = useTranslation()
  const recent = useEmojiPrefs((s) => s.recent)
  const emojis = useRealtime((s) => s.emojis)
  const quick = knownTokens([...recent, ...DEFAULT_RECENT], emojis)
    .filter((e, i, all) => all.indexOf(e) === i)
    .slice(0, 3)
  return quick.map((emoji) => (
    <button
      key={emoji}
      type="button"
      title={t('reactions.reactWith', { emoji: emojiLabel(emoji, emojis) })}
      aria-label={t('reactions.reactWith', { emoji: emojiLabel(emoji, emojis) })}
      onClick={() => onReact(emoji)}
      className="flex h-7 w-7 items-center justify-center rounded-md text-base hover:bg-surface-3 max-sm:hidden"
    >
      <EmojiGlyph value={emoji} />
    </button>
  ))
}

function ReplyPreview({ id, lookup, onJump }: { id: string; lookup: (id: string) => LocalMessage | undefined; onJump: (id: string) => void }) {
  const { t } = useTranslation()
  const known = lookup(id)
  const query = useQuery({ queryKey: ['message', id], queryFn: () => getMessage(id), enabled: !known, staleTime: 60_000, retry: false })
  const target = known ?? query.data
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const author = target?.author_id ? users[target.author_id] : undefined
  if (!target) {
    return (
      <p className="flex items-center gap-1 text-xs text-faint italic">
        <Icon name="reply" size={12} className="-scale-x-100" />
        {query.isError ? t('chat.replyDeleted') : t('app.loading')}
      </p>
    )
  }
  const text = markdownToText(target.content, (uid) => displayName(users[uid]), (rid) => roleName(roles[rid])) || (target.attachments.length > 0 ? t('chat.attachmentOnly') : '')
  const name = authorName(target, users)
  return (
    <button type="button" onClick={() => onJump(id)} className="flex max-w-full items-center gap-1.5 text-left text-xs text-muted hover:text-text" aria-label={t('chat.jumpToReply', { name })}>
      <Icon name="reply" size={12} className="shrink-0 -scale-x-100" />
      <Avatar name={name} url={author?.avatar_url} size={16} />
      <span className="shrink-0 font-medium">{name}</span>
      <span className="truncate">{text}</span>
    </button>
  )
}

function EditBox({ message, onDone }: { message: LocalMessage; onDone: () => void }) {
  const { t } = useTranslation()
  const limits = useRealtime((s) => s.limits)
  const [text, setText] = useState(message.content)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    const content = encodeCustomEmojis(text.trim(), emojiByName(useRealtime.getState().emojis))
    if (content === message.content) {
      onDone()
      return
    }
    if (!content && message.attachments.length === 0) return
    setBusy(true)
    try {
      await useMessages.getState().edit(message.id, content)
      onDone()
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
      setBusy(false)
    }
  }
  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      onDone()
    } else if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      void save()
    }
  }
  return (
    <div className="my-1 flex flex-col gap-1">
      <label className="sr-only" htmlFor={`edit-${message.id}`}>
        {t('chat.editMessage')}
      </label>
      <textarea
        id={`edit-${message.id}`}
        value={text}
        autoFocus
        disabled={busy}
        maxLength={limits?.max_message_length ?? 4000}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={onKeyDown}
        rows={Math.min(10, text.split('\n').length + 1)}
        className="w-full resize-y rounded-md border border-border bg-surface-2 px-3 py-2 text-sm focus:border-accent focus:outline-none"
      />
      <p className="text-xs text-muted">{t('chat.editHint')}</p>
    </div>
  )
}
