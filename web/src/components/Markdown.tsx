// Renders the Markdown tree from lib/markdown.ts as React elements. Nothing
// is ever inserted as HTML; links only use http(s) or mailto and open in a
// new tab without referrer.

import { Fragment, useMemo, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { CustomEmoji } from '../api/types'
import { roleColor } from '../lib/format'
import { parseMarkdown, type Block, type Inline } from '../lib/markdown'
import { useRealtime } from '../stores/realtime'
import { Icon } from './icons'

export interface MentionInfo {
  name: string
  /** The mention refers to the signed-in user (highlighted). */
  self: boolean
}

export interface MarkdownProps {
  source: string
  resolveMention?: (userId: string) => MentionInfo | null
  onMentionClick?: (userId: string, target: HTMLElement) => void
  /** Custom server emojis; unknown ones are shown as ":name:". */
  resolveEmoji?: (id: string) => CustomEmoji | undefined
  /** "document" renders real headings (release notes). */
  variant?: 'chat' | 'document'
  className?: string
}

interface Ctx {
  resolveMention?: MarkdownProps['resolveMention']
  onMentionClick?: MarkdownProps['onMentionClick']
  resolveEmoji?: MarkdownProps['resolveEmoji']
  variant: 'chat' | 'document'
  unknownUser: string
  unknownRole: string
}

export function Markdown({ source, resolveMention, onMentionClick, resolveEmoji, variant = 'chat', className = '' }: MarkdownProps) {
  const { t } = useTranslation()
  const blocks = useMemo(() => parseMarkdown(source), [source])
  const ctx: Ctx = { resolveMention, onMentionClick, resolveEmoji, variant, unknownUser: t('markdown.unknownUser'), unknownRole: t('markdown.unknownRole') }
  return <div className={`flex min-w-0 flex-col gap-1 break-words ${className}`}>{renderBlocks(blocks, ctx)}</div>
}

function renderBlocks(blocks: Block[], ctx: Ctx): ReactNode[] {
  return blocks.map((b, i) => <Fragment key={i}>{renderBlock(b, ctx)}</Fragment>)
}

function renderBlock(b: Block, ctx: Ctx): ReactNode {
  switch (b.type) {
    case 'paragraph':
      return <p className="whitespace-pre-wrap">{renderInline(b.children, ctx)}</p>
    case 'heading': {
      if (ctx.variant === 'document') {
        const Tag = b.level === 1 ? 'h3' : b.level === 2 ? 'h4' : 'h5'
        return <Tag className={`mt-2 font-semibold ${b.level === 1 ? 'text-lg' : b.level === 2 ? 'text-base' : 'text-sm'}`}>{renderInline(b.children, ctx)}</Tag>
      }
      return <p className={`font-bold ${b.level === 1 ? 'text-xl' : b.level === 2 ? 'text-lg' : 'text-base'}`}>{renderInline(b.children, ctx)}</p>
    }
    case 'code':
      return <CodeBlock lang={b.lang} text={b.text} />
    case 'quote':
      return <blockquote className="flex flex-col gap-1 border-l-4 border-border pl-3 text-muted">{renderBlocks(b.children, ctx)}</blockquote>
    case 'list': {
      const items = b.items.map((item, i) => (
        <li key={i} className="pl-1">
          {renderBlocks(item, ctx)}
        </li>
      ))
      return b.ordered ? (
        <ol start={b.start} className="list-decimal pl-6">
          {items}
        </ol>
      ) : (
        <ul className="list-disc pl-6">{items}</ul>
      )
    }
  }
}

function renderInline(nodes: Inline[], ctx: Ctx): ReactNode[] {
  return nodes.map((n, i) => {
    switch (n.type) {
      case 'text':
        return <Fragment key={i}>{n.text}</Fragment>
      case 'br':
        return <br key={i} />
      case 'code':
        return (
          <code key={i} className="rounded bg-surface-3 px-1 py-px font-mono text-[0.85em]">
            {n.text}
          </code>
        )
      case 'strong':
        return <strong key={i}>{renderInline(n.children, ctx)}</strong>
      case 'em':
        return <em key={i}>{renderInline(n.children, ctx)}</em>
      case 'u':
        return <u key={i}>{renderInline(n.children, ctx)}</u>
      case 'del':
        return <s key={i}>{renderInline(n.children, ctx)}</s>
      case 'spoiler':
        return <Spoiler key={i}>{renderInline(n.children, ctx)}</Spoiler>
      case 'link':
        return (
          <a key={i} href={n.href} target="_blank" rel="noopener noreferrer nofollow ugc" title={n.href} className="text-accent hover:underline">
            {renderInline(n.children, ctx)}
          </a>
        )
      case 'mention':
        return <Mention key={i} userId={n.userId} ctx={ctx} />
      case 'role':
        return <RoleMention key={i} roleId={n.roleId} unknown={ctx.unknownRole} />
      case 'emoji': {
        const emoji = ctx.resolveEmoji?.(n.id)
        if (!emoji) return <Fragment key={i}>{`:${n.name}:`}</Fragment>
        return (
          <img
            key={i}
            src={emoji.url}
            alt={`:${emoji.name}:`}
            title={`:${emoji.name}:`}
            draggable={false}
            loading="lazy"
            decoding="async"
            className="inline-block h-[1.375em] w-[1.375em] object-contain align-text-bottom"
          />
        )
      }
      case 'everyone':
        return (
          <span key={i} className="rounded bg-warning/20 px-0.5 font-medium text-warning">
            @everyone
          </span>
        )
    }
  })
}

function Mention({ userId, ctx }: { userId: string; ctx: Ctx }) {
  const info = ctx.resolveMention?.(userId) ?? null
  const label = `@${info?.name ?? ctx.unknownUser}`
  const cls = `rounded px-0.5 font-medium ${info?.self ? 'bg-warning/20 text-warning' : 'bg-accent/15 text-accent'}`
  if (ctx.onMentionClick && info) {
    const onClick = ctx.onMentionClick
    return (
      <button type="button" className={`${cls} hover:underline`} onClick={(e) => onClick(userId, e.currentTarget)}>
        {label}
      </button>
    )
  }
  return <span className={cls}>{label}</span>
}

/** A mentioned role in its color; roles of other servers and deleted roles have no name here. */
function RoleMention({ roleId, unknown }: { roleId: string; unknown: string }) {
  const role = useRealtime((s) => s.roles[roleId])
  const color = roleColor(role?.color)
  if (!role) return <span className="rounded bg-surface-3 px-0.5 font-medium text-muted">@{unknown}</span>
  return (
    <span
      className={`rounded px-0.5 font-medium ${color ? '' : 'bg-accent/15 text-accent'}`}
      style={color ? { color, background: `color-mix(in srgb, ${color} 16%, transparent)` } : undefined}
    >
      @{role.name}
    </span>
  )
}

function Spoiler({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  const [shown, setShown] = useState(false)
  if (shown) return <span className="rounded bg-surface-3 px-0.5">{children}</span>
  return (
    <span
      role="button"
      tabIndex={0}
      aria-label={t('markdown.showSpoiler')}
      title={t('markdown.showSpoiler')}
      onClick={() => setShown(true)}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          setShown(true)
        }
      }}
      className="cursor-pointer rounded bg-faint px-0.5 text-transparent select-none"
    >
      <span inert aria-hidden="true">
        {children}
      </span>
    </span>
  )
}

function CodeBlock({ lang, text }: { lang: string | null; text: string }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const copy = () => {
    navigator.clipboard
      ?.writeText(text)
      .then(() => {
        setCopied(true)
        setTimeout(() => setCopied(false), 1500)
      })
      .catch(() => undefined)
  }
  return (
    <div className="group relative my-0.5 max-w-full rounded-md border border-border bg-surface-2">
      <div className="flex items-center justify-between px-3 pt-1.5 text-[11px] text-faint">
        <span>{lang ?? ''}</span>
        <button
          type="button"
          onClick={copy}
          className="inline-flex items-center gap-1 rounded px-1 opacity-70 group-hover:opacity-100 hover:text-text focus:opacity-100"
        >
          <Icon name={copied ? 'check' : 'copy'} size={12} />
          {copied ? t('ui.copied') : t('ui.copy')}
        </button>
      </div>
      <pre className="overflow-x-auto px-3 pt-1 pb-2 font-mono text-[0.85em] leading-relaxed">
        <code>{text}</code>
      </pre>
    </div>
  )
}
