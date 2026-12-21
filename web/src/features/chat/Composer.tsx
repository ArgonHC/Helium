// Message composer: Markdown text with @mention and :emoji autocomplete, an
// emoji picker, replies, attachments with upload progress (picker, paste,
// drag and drop) and "arrow up to edit the last message".

import { useId, useRef, useState, type ChangeEvent, type ClipboardEvent, type FormEvent, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { conversationKey, type Conversation } from '../../api/chat'
import { Permission, hasPermission } from '../../api/permissions'
import { socket } from '../../api/socket'
import { Icon } from '../../components/icons'
import { Avatar, Button, IconButton } from '../../components/ui'
import { formatBytes, roleColor } from '../../lib/format'
import { markdownToText } from '../../lib/markdown'
import { encodeMentions, mentionQuery, mentionableRoles } from '../../lib/mentions'
import { useMessages, type LocalMessage } from '../../stores/messages'
import type { CustomEmoji } from '../../api/types'
import { rollInto } from '../apps/pnp/actions'
import type { RollCommand } from '../apps/pnp/command'
import { useActiveCharacter } from '../apps/pnp/store'
import { useRollCommands } from '../apps/pnp/useRollCommands'
import { customId, emojiByName, encodeCustomEmojis, searchCustom } from '../emoji/custom'
import { emojiQuery, searchEmojis, withTone } from '../emoji/data'
import { CustomEmojiImage } from '../emoji/EmojiGlyph'
import { EmojiPicker } from '../emoji/EmojiPicker'
import { useEmojiData, useEmojiPrefs } from '../emoji/store'
import { authorName, displayName, roleName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import type { Uploads } from './useUploads'

/** Unsent text per conversation, kept while switching channels. */
const drafts = new Map<string, string>()

interface Suggestion {
  id: string
  label: string
  detail: string
  insert: string
  avatar?: string | null
  /** Emoji suggestions show the emoji instead of an avatar. */
  emoji?: string
  /** Custom emoji suggestions show its image. */
  custom?: CustomEmoji
  /** Command suggestions (/roll) show the dice; start is where insert begins. */
  command?: { start: number }
  /** Role suggestions show a tag in the role's color (null: no color). */
  role?: { color: string | null }
}


export interface ComposerProps {
  conversation: Conversation
  placeholder: string
  maxLength: number
  uploads: Uploads
  canAttach: boolean
  replyTo: LocalMessage | null
  onCancelReply: () => void
  onEditLast: () => void
  /**
   * Thread composer: every message replies to `replyTo`, which is not shown
   * as a cancelable banner; the draft is kept per thread.
   */
  thread?: boolean
  /** Id of the text field (the main composer is "composer"). */
  inputId?: string
}

export function Composer({
  conversation,
  placeholder,
  maxLength,
  uploads,
  canAttach,
  replyTo,
  onCancelReply,
  onEditLast,
  thread = false,
  inputId = 'composer',
}: ComposerProps) {
  const { t, i18n } = useTranslation()
  const key = thread && replyTo ? `${conversationKey(conversation)}:thread:${replyTo.id}` : conversationKey(conversation)
  const listId = useId()
  const users = useRealtime((s) => s.users)
  const selfId = useRealtime((s) => s.selfId)
  const maxAttachments = useRealtime((s) => s.limits?.max_attachments ?? 0)
  const customEmojis = useRealtime((s) => s.emojis)
  const channelPerms = useRealtime((s) => (conversation.kind === 'channel' ? (s.channels[conversation.id]?.permissions ?? 0) : 0))
  // Shared channels also mention authors of other servers.
  const federated = useRealtime((s) => conversation.kind === 'channel' && !!s.channels[conversation.id]?.federation)
  const roles = useRealtime((s) => s.roles)
  const channel = useRealtime((s) => (conversation.kind === 'channel' ? s.channels[conversation.id] : undefined))
  const [text, setText] = useState(() => drafts.get(key) ?? '')
  const [caret, setCaret] = useState(0)
  const [active, setActive] = useState(0)
  const [dismissed, setDismissed] = useState<number | null>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const lastTyping = useRef(0)
  const [emojiButton, setEmojiButton] = useState<HTMLButtonElement | null>(null)
  const [pickerOpen, setPickerOpen] = useState(false)
  const tone = useEmojiPrefs((s) => s.tone)

  const rollCommands = useRollCommands(conversation)
  const activeCharacter = useActiveCharacter()
  const commandSuggestions = rollCommands && text.startsWith('/') && !thread ? rollCommands.suggest(text, caret) : []
  const mention = commandSuggestions.length > 0 ? null : mentionQuery(text, caret)
  const emoji = mention || commandSuggestions.length > 0 ? null : emojiQuery(text, caret)
  const { data: emojiData } = useEmojiData(i18n.language, emoji !== null)
  const token = mention ?? emoji ?? (commandSuggestions.length > 0 ? { start: commandSuggestions[0].start, query: '' } : null)
  const suggestions: Suggestion[] = []
  if (commandSuggestions.length > 0 && commandSuggestions[0].start !== dismissed) {
    for (const c of commandSuggestions) suggestions.push({ id: c.id, label: c.label, detail: c.detail, insert: c.insert, command: { start: c.start } })
  }
  if (emoji && emoji.start !== dismissed) {
    for (const e of searchCustom(Object.values(customEmojis), emoji.query, 4)) {
      suggestions.push({ id: `custom:${e.id}`, label: `:${e.name}:`, detail: '', insert: `:${e.name}:`, emoji: `c:${e.id}`, custom: e })
    }
    if (emojiData) {
      for (const e of searchEmojis(emojiData, emoji.query, 8 - suggestions.length)) {
        const glyph = withTone(e, tone)
        suggestions.push({ id: `emoji:${e.emoji}`, label: e.label, detail: '', insert: glyph, emoji: glyph })
      }
    }
  }
  if (mention && mention.start !== dismissed) {
    const q = mention.query.toLowerCase()
    if (conversation.kind === 'channel' && hasPermission(channelPerms, Permission.MentionEveryone) && 'everyone'.startsWith(q)) {
      suggestions.push({ id: 'everyone', label: '@everyone', detail: t('chat.mentionEveryone'), insert: '@everyone ' })
    }
    const matches = Object.values(users)
      .filter((u) => u.id !== selfId && (federated || !u.is_remote) && (u.username.toLowerCase().startsWith(q) || (u.display_name ?? '').toLowerCase().startsWith(q) || (q.length >= 2 && u.username.toLowerCase().includes(q))))
      .sort((a, b) => Number(a.presence === 'offline') - Number(b.presence === 'offline') || a.username.localeCompare(b.username))
      .slice(0, 8)
    for (const u of matches) suggestions.push({ id: u.id, label: displayName(u), detail: `@${u.username}`, insert: `@${u.username} `, avatar: u.avatar_url })
    const roleMatches = mentionableRoles(roles, channel)
      .filter((r) => r.name.toLowerCase().startsWith(q) || (q.length >= 2 && r.name.toLowerCase().includes(q)))
      .slice(0, 4)
    for (const r of roleMatches) {
      suggestions.push({ id: `role:${r.id}`, label: `@${r.name}`, detail: t('chat.mentionRole'), insert: `@${r.name} `, role: { color: roleColor(r.color) } })
    }
  }
  const open = suggestions.length > 0
  const selected = Math.min(active, suggestions.length - 1)

  const setValue = (value: string) => {
    setText(value)
    if (value) drafts.set(key, value)
    else drafts.delete(key)
  }

  const typing = (value: string) => {
    const now = Date.now()
    if (value && now - lastTyping.current > 3000) {
      lastTyping.current = now
      socket.send('typing', conversation.kind === 'channel' ? { channel_id: conversation.id } : { dm_id: conversation.id })
    }
  }

  const onChange = (e: ChangeEvent<HTMLTextAreaElement>) => {
    setValue(e.target.value)
    setCaret(e.target.selectionStart)
    setActive(0)
    setDismissed(null)
    typing(e.target.value)
  }

  const replace = (start: number, end: number, value: string, focus = true) => {
    const next = text.slice(0, start) + value + text.slice(end)
    const pos = start + value.length
    setValue(next)
    setCaret(pos)
    if (!focus) return
    requestAnimationFrame(() => {
      inputRef.current?.focus()
      inputRef.current?.setSelectionRange(pos, pos)
    })
  }

  const insert = (s: Suggestion) => {
    if (!token) return
    if (s.emoji) useEmojiPrefs.getState().used(s.emoji)
    replace(token.start, caret, s.insert)
  }

  /** Inserts a picked emoji at the caret (or over the selection). */
  const insertEmoji = (value: string, keepOpen: boolean) => {
    const el = inputRef.current
    const id = customId(value)
    const name = id ? customEmojis[id]?.name : undefined
    if (id && !name) return
    replace(el?.selectionStart ?? text.length, el?.selectionEnd ?? text.length, name ? `:${name}:` : value, !keepOpen)
    if (!keepOpen) setPickerOpen(false)
  }

  /** Runs a "/roll" command; true when the text was one. */
  const runCommand = async (): Promise<boolean> => {
    const cmd = rollCommands?.parse(text)
    if (!cmd) return false
    if (cmd.type === 'help') {
      toast(cmd.secret ? 'apps.pnp.command.helpSecret' : 'apps.pnp.command.help', 'info')
      return true
    }
    const original = text
    const reply = replyTo?.id
    setValue('')
    onCancelReply()
    const ok =
      cmd.type === 'dice'
        ? await rollInto(conversation, { input: cmd.input, secret: cmd.secret, reply_to_id: reply })
        : await runCheck(cmd, reply)
    if (!ok && !drafts.get(key)) setValue(original)
    return true
  }

  const runCheck = async (cmd: Extract<RollCommand, { type: 'check' }>, reply: string | undefined) => {
    if (!activeCharacter) {
      toast('apps.pnp.command.noCharacter', 'error')
      return false
    }
    return rollInto(conversation, {
      check: cmd.check,
      character_id: activeCharacter.id,
      mode: cmd.mode,
      extra: cmd.extra,
      label: cmd.label,
      secret: cmd.secret,
      reply_to_id: reply,
    })
  }

  const send = async (e?: FormEvent) => {
    e?.preventDefault()
    if (uploads.busy) return
    if (!thread && (await runCommand())) return
    const byName = new Map(
      Object.values(useRealtime.getState().users)
        .filter((u) => federated || !u.is_remote)
        .map((u) => [u.username.toLowerCase(), u.id]),
    )
    const rt = useRealtime.getState()
    const content = encodeCustomEmojis(
      encodeMentions(
        text.trim(),
        (name) => byName.get(name),
        conversation.kind === 'channel' ? mentionableRoles(rt.roles, rt.channels[conversation.id]) : [],
      ),
      emojiByName(rt.emojis),
    )
    const hasFiles = uploads.items.some((u) => u.status === 'done')
    if (!content && !hasFiles) return
    if (content.length > maxLength) {
      toast('chat.tooLong', 'error', { max: maxLength })
      return
    }
    const attachments = uploads.take()
    setValue('')
    onCancelReply()
    await useMessages.getState().send(conversation, content, { replyTo: replyTo?.id, attachments })
  }

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        setActive((selected + (e.key === 'ArrowDown' ? 1 : suggestions.length - 1)) % suggestions.length)
        return
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault()
        insert(suggestions[selected])
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        setDismissed(token?.start ?? null)
        return
      }
    }
    if (e.key === 'Escape' && replyTo) {
      e.preventDefault()
      onCancelReply()
      return
    }
    if (e.key === 'ArrowUp' && !text && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) {
      e.preventDefault()
      onEditLast()
      return
    }
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      void send()
    }
  }

  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    if (!canAttach || e.clipboardData.files.length === 0) return
    e.preventDefault()
    const err = uploads.add(e.clipboardData.files)
    if (err) toast(err, 'error', { max: maxAttachments })
  }

  const pick = (e: ChangeEvent<HTMLInputElement>) => {
    if (e.target.files) {
      const err = uploads.add(e.target.files)
      if (err) toast(err, 'error', { max: maxAttachments })
    }
    e.target.value = ''
  }

  const canSend = (text.trim().length > 0 || uploads.items.some((u) => u.status === 'done')) && !uploads.busy

  return (
    <form onSubmit={send} className="relative min-h-footer border-t border-border px-4 py-3">
      {replyTo && !thread && (
        <div className="mb-2 flex items-center gap-2 rounded-md bg-surface-2 px-3 py-1.5 text-xs text-muted">
          <Icon name="reply" size={14} />
          <span className="truncate">
            {t('chat.replyingTo', { name: authorName(replyTo, users) })}{' '}
            <span className="text-text">{markdownToText(replyTo.content, (id) => displayName(users[id]), (id) => roleName(roles[id])).slice(0, 120)}</span>
          </span>
          <IconButton icon="close" size="sm" label={t('chat.cancelReply')} className="ml-auto" onClick={onCancelReply} />
        </div>
      )}
      {uploads.items.length > 0 && (
        <ul className="mb-2 flex flex-wrap gap-2" aria-label={t('chat.pendingAttachments')}>
          {uploads.items.map((u) => (
            <li key={u.id} className="relative flex w-48 flex-col gap-1 rounded-md border border-border bg-surface-2 p-2">
              <div className="flex items-center gap-2">
                {u.preview ? <img src={u.preview} alt="" className="h-10 w-10 rounded object-cover" /> : <Icon name="file" size={24} className="text-faint" />}
                <div className="min-w-0 flex-1">
                  <p className="truncate text-xs">{u.name}</p>
                  <p className="text-[11px] text-muted">{formatBytes(u.size, i18n.language)}</p>
                </div>
                <IconButton icon="close" size="sm" label={t('chat.removeAttachment', { name: u.name })} onClick={() => uploads.remove(u.id)} />
              </div>
              {u.status === 'uploading' && (
                <div
                  role="progressbar"
                  aria-label={t('chat.uploading', { name: u.name })}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={Math.round(u.progress * 100)}
                  className="h-1 overflow-hidden rounded-full bg-surface-3"
                >
                  <div className="h-full bg-accent transition-[width]" style={{ width: `${Math.round(u.progress * 100)}%` }} />
                </div>
              )}
              {u.status === 'error' && <p className="text-[11px] text-danger">{u.error}</p>}
            </li>
          ))}
        </ul>
      )}
      {open && (
        <ul id={listId} role="listbox" aria-label={t(emoji ? 'emoji.suggestions' : 'chat.mentionSuggestions')} className="absolute right-4 bottom-full left-4 mb-1 max-h-64 overflow-y-auto rounded-lg border border-border bg-surface-2 p-1 shadow-xl">
          {suggestions.map((s, i) => (
            <li
              key={s.id}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === selected}
              onMouseDown={(e) => {
                e.preventDefault()
                insert(s)
              }}
              onMouseEnter={() => setActive(i)}
              className={`flex cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-sm ${i === selected ? 'bg-surface-3' : ''}`}
            >
              {s.command ? (
                <Icon name="dice" size={20} className="text-accent" />
              ) : s.custom ? (
                <span className="w-5 text-center text-lg leading-none">
                  <CustomEmojiImage emoji={s.custom} />
                </span>
              ) : s.emoji ? (
                <span className="w-5 text-center font-emoji text-lg leading-none">{s.emoji}</span>
              ) : s.id === 'everyone' ? (
                <Icon name="users" size={20} className="text-faint" />
              ) : s.role ? (
                <span className="w-5 text-center" style={s.role.color ? { color: s.role.color } : undefined}>
                  <Icon name="at" size={18} className={s.role.color ? '' : 'text-accent'} />
                </span>
              ) : (
                <Avatar name={s.label} url={s.avatar} size={20} />
              )}
              <span className="truncate">{s.label}</span>
              <span className="ml-auto truncate text-xs text-muted">{s.detail}</span>
            </li>
          ))}
        </ul>
      )}
      <div className="flex items-end gap-2">
        {canAttach && (
          <>
            <IconButton icon="paperclip" label={t('chat.attach')} onClick={() => fileRef.current?.click()} />
            <input ref={fileRef} type="file" multiple hidden onChange={pick} tabIndex={-1} />
          </>
        )}
        <label className="sr-only" htmlFor={inputId}>
          {t('chat.message')}
        </label>
        <textarea
          ref={inputRef}
          id={inputId}
          rows={Math.min(8, Math.max(1, text.split('\n').length))}
          value={text}
          maxLength={maxLength + 200}
          onChange={onChange}
          onKeyDown={onKeyDown}
          onKeyUp={(e) => setCaret(e.currentTarget.selectionStart)}
          onClick={(e) => setCaret(e.currentTarget.selectionStart)}
          onPaste={onPaste}
          placeholder={placeholder}
          aria-controls={open ? listId : undefined}
          aria-activedescendant={open ? `${listId}-${selected}` : undefined}
          aria-autocomplete="list"
          className="max-h-60 min-h-10 flex-1 resize-none rounded-md border border-border bg-surface-2 px-3 py-2 text-sm focus:border-accent focus:outline-none"
        />
        <IconButton
          ref={setEmojiButton}
          icon="smile"
          label={t('emoji.insert')}
          aria-expanded={pickerOpen}
          aria-haspopup="dialog"
          onClick={() => setPickerOpen((v) => !v)}
        />
        {pickerOpen && emojiButton && <EmojiPicker anchor={emojiButton} label={t('emoji.insert')} onSelect={insertEmoji} onClose={() => setPickerOpen(false)} />}
        <Button type="submit" disabled={!canSend}>
          {t('chat.send')}
        </Button>
      </div>
      {text.length > maxLength - 200 && (
        <p className={`mt-1 text-right text-xs ${text.length > maxLength ? 'text-danger' : 'text-muted'}`}>
          {text.length}/{maxLength}
        </p>
      )}
    </form>
  )
}
