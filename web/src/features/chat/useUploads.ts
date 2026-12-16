// Pending attachments of the composer: uploads start as soon as files are
// picked, dropped or pasted and report their progress.

import { useCallback, useEffect, useRef, useState } from 'react'
import { uploadFile } from '../../api/chat'
import type { AttachmentView, Limits } from '../../api/types'
import { apiErrorText } from '../../i18n'
import { randomId } from '../../lib/id'

export interface PendingUpload {
  id: string
  name: string
  size: number
  type: string
  /** 0-1 */
  progress: number
  status: 'uploading' | 'done' | 'error'
  error?: string
  result?: AttachmentView
  /** Object URL for image previews. */
  preview?: string
}

export interface Uploads {
  items: PendingUpload[]
  busy: boolean
  add: (files: FileList | File[]) => string | null
  remove: (id: string) => void
  /** Finished attachments; clears the list. */
  take: () => AttachmentView[]
}

export function useUploads(limits: Limits | null): Uploads {
  const [items, setItems] = useState<PendingUpload[]>([])
  const controllers = useRef(new Map<string, AbortController>())
  const itemsRef = useRef<PendingUpload[]>([])
  useEffect(() => {
    itemsRef.current = items
  }, [items])

  // Abort running uploads and release previews when the composer goes away.
  useEffect(() => {
    const ctrls = controllers.current
    const list = itemsRef
    return () => {
      for (const c of ctrls.values()) c.abort()
      for (const item of list.current) if (item.preview) URL.revokeObjectURL(item.preview)
    }
  }, [])

  const update = (id: string, patch: Partial<PendingUpload>) => setItems((list) => list.map((u) => (u.id === id ? { ...u, ...patch } : u)))

  const add = useCallback(
    (files: FileList | File[]): string | null => {
      if (!limits?.uploads_enabled) return 'errors.uploads_disabled'
      const list = [...files]
      if (list.length === 0) return null
      if (itemsRef.current.length + list.length > limits.max_attachments) return 'chat.tooManyFiles'
      const tooLarge = list.find((f) => f.size > limits.max_upload_bytes)
      if (tooLarge) return 'errors.file_too_large'
      const added: PendingUpload[] = list.map((f) => ({
        id: randomId(8),
        name: f.name || 'file',
        size: f.size,
        type: f.type,
        progress: 0,
        status: 'uploading',
        preview: f.type.startsWith('image/') && f.type !== 'image/svg+xml' ? URL.createObjectURL(f) : undefined,
      }))
      itemsRef.current = [...itemsRef.current, ...added]
      setItems((cur) => [...cur, ...added])
      added.forEach((item, i) => {
        const ctrl = new AbortController()
        controllers.current.set(item.id, ctrl)
        uploadFile(list[i], { signal: ctrl.signal, onProgress: (loaded, total) => update(item.id, { progress: total > 0 ? loaded / total : 0 }) })
          .then((f) =>
            update(item.id, {
              status: 'done',
              progress: 1,
              result: { id: f.id, name: f.name, mime_type: f.mime_type, size: f.size, width: f.width, height: f.height, url: f.url },
            }),
          )
          .catch((err: unknown) => {
            if (err instanceof DOMException && err.name === 'AbortError') return
            update(item.id, { status: 'error', error: apiErrorText(err) })
          })
          .finally(() => controllers.current.delete(item.id))
      })
      return null
    },
    [limits],
  )

  const remove = useCallback((id: string) => {
    controllers.current.get(id)?.abort()
    controllers.current.delete(id)
    setItems((list) => {
      const item = list.find((u) => u.id === id)
      if (item?.preview) URL.revokeObjectURL(item.preview)
      return list.filter((u) => u.id !== id)
    })
  }, [])

  const take = useCallback((): AttachmentView[] => {
    const done = itemsRef.current.filter((u) => u.status === 'done' && u.result)
    for (const u of itemsRef.current) if (u.preview) URL.revokeObjectURL(u.preview)
    itemsRef.current = []
    setItems([])
    return done.map((u) => u.result as AttachmentView)
  }, [])

  return { items, busy: items.some((u) => u.status === 'uploading'), add, remove, take }
}
