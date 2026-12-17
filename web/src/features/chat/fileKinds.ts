// Attachment kinds shared by the message view and the media gallery.

import type { AttachmentView } from '../../api/types'

/** Raster images shown inline and in the lightbox (SVG is offered as a file). */
export function isImage(a: AttachmentView): boolean {
  return a.mime_type.startsWith('image/') && a.mime_type !== 'image/svg+xml'
}
