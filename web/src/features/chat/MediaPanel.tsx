// Media gallery of a conversation: images and videos as a grid with a
// lightbox, or all files as a list, each with a jump to its message.

import { useInfiniteQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { conversationKey, listMedia, type Conversation } from '../../api/chat'
import type { MediaItem } from '../../api/types'
import { Icon } from '../../components/icons'
import { Alert, Button, EmptyState, IconButton, Spinner } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatBytes, formatDateTime } from '../../lib/format'
import { displayName, useRealtime } from '../../stores/realtime'
import { Lightbox } from './Attachments'
import { isImage } from './fileKinds'
import { mediaPageMessages } from './panels'
import { SidePanel } from './SidePanel'

const PAGE = 30

function isVisual(item: MediaItem): boolean {
  return isImage(item.attachment) || item.attachment.mime_type.startsWith('video/')
}

export interface MediaPanelProps {
  conversation: Conversation
  onJump: (id: string) => void
  onClose: () => void
}

export function MediaPanel({ conversation, onJump, onClose }: MediaPanelProps) {
  const { t, i18n } = useTranslation()
  const users = useRealtime((s) => s.users)
  const [kind, setKind] = useState<'media' | 'all'>('media')
  const [open, setOpen] = useState<number | null>(null)
  const media = useInfiniteQuery({
    queryKey: ['media', conversationKey(conversation), kind],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam, signal }) => listMedia(conversation, { before: pageParam, kind, limit: PAGE }, signal),
    getNextPageParam: (last) => (mediaPageMessages(last) === PAGE ? last[last.length - 1].message_id : undefined),
    staleTime: 0,
  })
  const items = media.data?.pages.flat() ?? []
  const visual = items.filter(isVisual)

  const jump = (messageId: string) => {
    setOpen(null)
    onJump(messageId)
  }

  return (
    <SidePanel title={t('gallery.title')} closeLabel={t('gallery.close')} onClose={onClose}>
      <div role="group" aria-label={t('gallery.kind')} className="flex gap-1 border-b border-border p-2">
        {(['media', 'all'] as const).map((k) => (
          <button
            key={k}
            type="button"
            aria-pressed={kind === k}
            onClick={() => setKind(k)}
            className={`flex-1 rounded-md px-2 py-1 text-sm ${kind === k ? 'bg-surface-3 font-medium text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`}
          >
            {t(k === 'media' ? 'gallery.media' : 'gallery.files')}
          </button>
        ))}
      </div>
      <div className="flex-1 overflow-y-auto p-2" aria-live="polite">
        {media.isPending && (
          <div className="flex justify-center p-4 text-muted">
            <Spinner label={t('app.loading')} />
          </div>
        )}
        {media.isError && <Alert>{apiErrorText(media.error)}</Alert>}
        {media.isSuccess && items.length === 0 && <EmptyState icon="image" title={t(kind === 'media' ? 'gallery.emptyMedia' : 'gallery.emptyFiles')} />}
        {kind === 'media' ? (
          <ul className="grid grid-cols-3 gap-1">
            {visual.map((it, i) => (
              <li key={`${it.message_id}:${it.attachment.id}`}>
                <button
                  type="button"
                  onClick={() => setOpen(i)}
                  className="relative block aspect-square w-full overflow-hidden rounded-md border border-border bg-surface-2"
                  aria-label={t('gallery.open', { name: it.attachment.name })}
                >
                  {isImage(it.attachment) ? (
                    <img src={it.attachment.url} alt="" loading="lazy" decoding="async" className="h-full w-full object-cover" />
                  ) : (
                    <>
                      <video src={it.attachment.url} preload="metadata" muted playsInline className="h-full w-full object-cover" />
                      <span className="absolute inset-0 flex items-center justify-center bg-black/30 text-white">
                        <Icon name="play" size={22} />
                      </span>
                    </>
                  )}
                </button>
              </li>
            ))}
          </ul>
        ) : (
          <ul className="flex flex-col gap-1">
            {items.map((it) => {
              const a = it.author_id ? users[it.author_id] : undefined
              return (
                <li key={`${it.message_id}:${it.attachment.id}`} className="flex items-center gap-2 rounded-md p-2 hover:bg-surface-2">
                  <Icon name={isVisual(it) ? 'image' : 'file'} size={22} className="shrink-0 text-faint" />
                  <div className="min-w-0 flex-1">
                    <a href={it.attachment.url} download={it.attachment.name} className="block truncate text-sm text-accent hover:underline">
                      {it.attachment.name}
                    </a>
                    <p className="truncate text-[11px] text-muted">
                      {formatBytes(it.attachment.size, i18n.language)} · {displayName(a)} · {formatDateTime(it.created_at, i18n.language)}
                    </p>
                  </div>
                  <IconButton icon="message" size="sm" label={t('gallery.jump')} onClick={() => jump(it.message_id)} />
                </li>
              )
            })}
          </ul>
        )}
        {media.hasNextPage && (
          <div className="flex justify-center p-2">
            <Button variant="secondary" busy={media.isFetchingNextPage} onClick={() => void media.fetchNextPage()}>
              {t('gallery.more')}
            </Button>
          </div>
        )}
      </div>
      {open !== null && visual[open] && (
        <Lightbox
          images={visual.map((it) => it.attachment)}
          index={open}
          onIndex={setOpen}
          onClose={() => setOpen(null)}
          onJump={(i) => jump(visual[i].message_id)}
        />
      )}
    </SidePanel>
  )
}
