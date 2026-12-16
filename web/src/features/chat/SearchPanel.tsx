// Full-text message search (this channel or everywhere) with jump to result.

import { useInfiniteQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { searchMessages } from '../../api/chat'
import type { MessageView } from '../../api/types'
import { SelectField } from '../../components/form'
import { Alert, Avatar, Button, IconButton, Spinner, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatDateTime } from '../../lib/format'
import { markdownToText } from '../../lib/markdown'
import { displayName, useRealtime } from '../../stores/realtime'

const PAGE = 25

export function SearchPanel({ channelId, onClose }: { channelId?: string; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const users = useRealtime((s) => s.users)
  const channels = useRealtime((s) => s.channels)
  const dms = useRealtime((s) => s.dms)
  const [input, setInput] = useState('')
  const [scope, setScope] = useState<'here' | 'all'>(channelId ? 'here' : 'all')
  const [author, setAuthor] = useState('')
  const [query, setQuery] = useState<{ q: string; channel?: string; author?: string } | null>(null)

  const results = useInfiniteQuery({
    queryKey: ['search', query],
    enabled: query !== null,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam, signal }) =>
      searchMessages({ q: query?.q ?? '', channel_id: query?.channel, author_id: query?.author, before: pageParam, limit: PAGE }, signal),
    getNextPageParam: (last) => (last.length === PAGE ? last[last.length - 1].id : undefined),
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const q = input.trim()
    if (!q) return
    setQuery({ q, channel: scope === 'here' ? channelId : undefined, author: author || undefined })
  }

  const open = (m: MessageView) => {
    if (m.channel_id) navigate(`/channels/${m.channel_id}?message=${m.id}`)
    else if (m.dm_id) navigate(`/dms/${m.dm_id}?message=${m.id}`)
  }

  const where = (m: MessageView) => {
    if (m.channel_id) return `# ${channels[m.channel_id]?.name ?? '?'}`
    const dm = m.dm_id ? dms[m.dm_id] : undefined
    return dm ? displayName(users[dm.user_id]) : ''
  }

  const items = results.data?.pages.flat() ?? []
  const authors = Object.values(users).sort((a, b) => displayName(a).localeCompare(displayName(b)))

  return (
    <aside aria-label={t('search.title')} className="flex w-full shrink-0 flex-col border-l border-border bg-surface md:w-80">
      <header className="flex h-12 items-center justify-between border-b border-border px-3">
        <h2 className="font-semibold">{t('search.title')}</h2>
        <IconButton icon="close" size="sm" label={t('search.close')} onClick={onClose} />
      </header>
      <form onSubmit={submit} className="flex flex-col gap-2 border-b border-border p-3">
        <TextField label={t('search.query')} type="search" value={input} onChange={(e) => setInput(e.target.value)} maxLength={200} data-autofocus autoFocus />
        {channelId && (
          <SelectField
            label={t('search.scope')}
            value={scope}
            onChange={(e) => setScope(e.target.value as 'here' | 'all')}
            options={[
              { value: 'here', label: t('search.here') },
              { value: 'all', label: t('search.everywhere') },
            ]}
          />
        )}
        <SelectField
          label={t('search.author')}
          value={author}
          onChange={(e) => setAuthor(e.target.value)}
          options={[{ value: '', label: t('search.anyone') }, ...authors.map((u) => ({ value: u.id, label: displayName(u) }))]}
        />
        <Button type="submit" disabled={!input.trim()}>
          {t('search.submit')}
        </Button>
      </form>
      <div className="flex-1 overflow-y-auto p-2" aria-live="polite">
        {results.isFetching && items.length === 0 && (
          <div className="flex justify-center p-4 text-muted">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {results.isError && <Alert>{apiErrorText(results.error)}</Alert>}
        {query && results.isSuccess && items.length === 0 && <p className="p-4 text-center text-sm text-muted">{t('search.none')}</p>}
        <ol className="flex flex-col gap-1">
          {items.map((m) => {
            const a = m.author_id ? users[m.author_id] : undefined
            return (
              <li key={m.id}>
                <button type="button" onClick={() => open(m)} className="flex w-full gap-2 rounded-md p-2 text-left hover:bg-surface-2">
                  <Avatar name={displayName(a)} url={a?.avatar_url} size={28} />
                  <span className="min-w-0 flex-1">
                    <span className="flex items-baseline gap-2 text-xs">
                      <span className="font-medium text-text">{displayName(a)}</span>
                      <span className="truncate text-muted">{where(m)}</span>
                    </span>
                    <span className="line-clamp-3 text-sm">{markdownToText(m.content, (id) => displayName(users[id]))}</span>
                    <span className="text-[11px] text-faint">{formatDateTime(m.created_at, i18n.language)}</span>
                  </span>
                </button>
              </li>
            )
          })}
        </ol>
        {results.hasNextPage && (
          <div className="flex justify-center p-2">
            <Button variant="secondary" busy={results.isFetchingNextPage} onClick={() => void results.fetchNextPage()}>
              {t('search.more')}
            </Button>
          </div>
        )}
      </div>
    </aside>
  )
}
