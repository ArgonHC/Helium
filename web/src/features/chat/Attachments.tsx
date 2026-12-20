// Message attachments (images with a lightbox, video and audio players,
// other files) and link previews.

import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import type { AttachmentView, EmbedView } from '../../api/types'
import { Icon } from '../../components/icons'
import { IconButton } from '../../components/ui'
import { formatBytes } from '../../lib/format'
import { isImage } from './fileKinds'

/** Scales width/height into a box without upscaling. */
function fit(w: number | undefined, h: number | undefined, maxW: number, maxH: number): { width?: number; height?: number } {
  if (!w || !h) return {}
  const scale = Math.min(1, maxW / w, maxH / h)
  return { width: Math.round(w * scale), height: Math.round(h * scale) }
}

export function Attachments({ items }: { items: AttachmentView[] }) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState<number | null>(null)
  const images = items.filter(isImage)
  return (
    <>
      <ul className="mt-1 flex flex-wrap gap-2" aria-label={t('chat.attachments')}>
        {items.map((a) => {
          if (isImage(a)) {
            const size = fit(a.width, a.height, 400, 300)
            return (
              <li key={a.id}>
                <button
                  type="button"
                  onClick={() => setOpen(images.indexOf(a))}
                  className="block overflow-hidden rounded-md border border-border bg-surface-2"
                  aria-label={t('chat.openImage', { name: a.name })}
                >
                  <img src={a.url} alt={a.name} loading="lazy" decoding="async" {...size} className="max-h-72 max-w-full object-contain" />
                </button>
              </li>
            )
          }
          if (a.mime_type.startsWith('video/')) {
            return (
              <li key={a.id} className="max-w-full">
                <video src={a.url} controls preload="metadata" playsInline className="max-h-80 max-w-full rounded-md border border-border bg-black" aria-label={a.name} {...fit(a.width, a.height, 480, 320)} />
              </li>
            )
          }
          if (a.mime_type.startsWith('audio/')) {
            return (
              <li key={a.id} className="flex w-80 max-w-full flex-col gap-1 rounded-md border border-border bg-surface-2 p-2">
                <span className="flex items-center gap-2 truncate text-sm">
                  <Icon name="waves" size={16} className="text-faint" />
                  {a.name}
                </span>
                <audio src={a.url} controls preload="metadata" className="w-full" aria-label={a.name} />
              </li>
            )
          }
          return (
            <li key={a.id} className="flex w-80 max-w-full items-center gap-3 rounded-md border border-border bg-surface-2 px-3 py-2">
              <Icon name="file" size={24} className="text-faint" />
              <div className="min-w-0 flex-1">
                <a href={a.url} download={a.name} className="block truncate text-sm text-accent hover:underline">
                  {a.name}
                </a>
                <span className="text-xs text-muted">{formatBytes(a.size, i18n.language)}</span>
              </div>
              <a href={a.url} download={a.name} aria-label={t('chat.download', { name: a.name })} className="rounded p-1 text-muted hover:bg-surface-3 hover:text-text">
                <Icon name="download" size={18} />
              </a>
            </li>
          )
        })}
      </ul>
      {open !== null && images[open] && <Lightbox images={images} index={open} onIndex={setOpen} onClose={() => setOpen(null)} />}
    </>
  )
}

export interface LightboxProps {
  /** Images (and videos, for the media gallery). */
  images: AttachmentView[]
  index: number
  onIndex: (i: number) => void
  onClose: () => void
  /** Shows a button that jumps to the message of the current item. */
  onJump?: (index: number) => void
}

/** Full-screen image viewer with keyboard navigation. */
export function Lightbox({ images, index, onIndex, onClose, onJump }: LightboxProps) {
  const { t } = useTranslation()
  const img = images[index]
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      else if (e.key === 'ArrowRight' && index < images.length - 1) onIndex(index + 1)
      else if (e.key === 'ArrowLeft' && index > 0) onIndex(index - 1)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [index, images.length, onClose, onIndex])
  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={img.name}
      className="fixed inset-0 z-40 flex flex-col bg-black/90 pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div className="flex items-center gap-2 px-4 py-2 text-sm text-white">
        <span className="flex-1 truncate">{img.name}</span>
        {images.length > 1 && <span className="text-white/70">{t('chat.imageCount', { index: index + 1, total: images.length })}</span>}
        {onJump && (
          <button type="button" onClick={() => onJump(index)} className="flex items-center gap-1.5 rounded px-2 py-1.5 text-white/80 hover:bg-white/10 hover:text-white">
            <Icon name="message" size={16} />
            {t('gallery.jump')}
          </button>
        )}
        <a href={img.url} download={img.name} className="rounded p-1.5 text-white/80 hover:bg-white/10 hover:text-white" aria-label={t('chat.download', { name: img.name })}>
          <Icon name="download" size={18} />
        </a>
        <a href={img.url} target="_blank" rel="noopener noreferrer" className="rounded p-1.5 text-white/80 hover:bg-white/10 hover:text-white" aria-label={t('chat.openOriginal')}>
          <Icon name="external" size={18} />
        </a>
        <IconButton icon="close" label={t('ui.close')} className="text-white/80 hover:bg-white/10 hover:text-white" onClick={onClose} autoFocus />
      </div>
      <div className="relative flex min-h-0 flex-1 items-center justify-center p-4" onClick={(e) => e.target === e.currentTarget && onClose()}>
        {index > 0 && (
          <IconButton icon="chevronLeft" size="lg" label={t('ui.previous')} className="absolute left-4 bg-black/50 text-white hover:bg-black/70" onClick={() => onIndex(index - 1)} />
        )}
        {img.mime_type.startsWith('video/') ? (
          <video key={img.id} src={img.url} controls autoPlay playsInline className="max-h-full max-w-full" aria-label={img.name} />
        ) : (
          <img src={img.url} alt={img.name} className="max-h-full max-w-full object-contain" />
        )}
        {index < images.length - 1 && (
          <IconButton icon="chevronRight" size="lg" label={t('ui.next')} className="absolute right-4 bg-black/50 text-white hover:bg-black/70" onClick={() => onIndex(index + 1)} />
        )}
      </div>
    </div>,
    document.body,
  )
}

export function Embeds({ items }: { items: EmbedView[] }) {
  if (items.length === 0) return null
  return (
    <ul className="mt-1 flex flex-col gap-2">
      {items.map((e) => (
        <li key={e.url} className="flex max-w-lg gap-3 rounded-md border-l-4 border-accent bg-surface-2 p-3">
          <div className="min-w-0 flex-1">
            {e.site_name && <p className="text-xs text-muted">{e.site_name}</p>}
            <a href={e.url} target="_blank" rel="noopener noreferrer nofollow ugc" className="line-clamp-2 font-medium text-accent hover:underline">
              {e.title ?? e.url}
            </a>
            {e.description && <p className="mt-1 line-clamp-3 text-sm text-muted">{e.description}</p>}
          </div>
          {e.image_url && <img src={e.image_url} alt="" loading="lazy" className="h-20 w-20 shrink-0 rounded object-cover" />}
        </li>
      ))}
    </ul>
  )
}
