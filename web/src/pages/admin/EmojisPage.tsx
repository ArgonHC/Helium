// Custom server emojis: upload images, rename and delete them. The list comes
// from the realtime store, which every change updates (emojis.update).

import { useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { createEmoji, deleteEmoji, renameEmoji } from '../../api/emojis'
import { isApiError } from '../../api/errors'
import type { CustomEmoji } from '../../api/types'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section } from '../../components/form'
import { Alert, Button, EmptyState, IconButton, TextField } from '../../components/ui'
import { emojiNameFromFile, MAX_EMOJIS, validEmojiName } from '../../features/emoji/custom'
import { apiErrorText } from '../../i18n'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const ACCEPT = 'image/png,image/jpeg,image/gif,image/webp'
const MAX_BYTES = 2 * 1024 * 1024

function UploadForm({ count }: { count: number }) {
  const { t } = useTranslation()
  const fileRef = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState<string | null>(null)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)

  const choose = (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0] ?? null
    e.target.value = ''
    if (!f) return
    setError(f.size > MAX_BYTES ? { field: 'file', text: t('admin.emojis.tooLarge') } : null)
    if (preview) URL.revokeObjectURL(preview)
    setFile(f)
    setPreview(URL.createObjectURL(f))
    if (!name) setName(emojiNameFromFile(f.name))
  }

  const reset = () => {
    if (preview) URL.revokeObjectURL(preview)
    setFile(null)
    setPreview(null)
    setName('')
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!file || !validEmojiName(name)) return
    setBusy(true)
    setError(null)
    try {
      const created = await createEmoji(name, file, file.name)
      toast('admin.emojis.created', 'success', { name: created.name })
      reset()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const full = count >= MAX_EMOJIS
  const nameError = name && !validEmojiName(name) ? t('admin.emojis.nameRule') : error?.field === 'name' ? error.text : null
  return (
    <Section title={t('admin.emojis.upload')} description={t('admin.emojis.uploadHint')}>
      <form onSubmit={(e) => void submit(e)} className="flex flex-wrap items-end gap-4">
        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={() => fileRef.current?.click()}
            disabled={full}
            aria-label={t('admin.emojis.chooseImage')}
            className="flex h-16 w-16 items-center justify-center overflow-hidden rounded-lg border border-dashed border-border bg-surface-2 text-xs text-muted hover:border-accent disabled:opacity-50"
          >
            {preview ? <img src={preview} alt="" className="h-12 w-12 object-contain" /> : t('admin.emojis.image')}
          </button>
          <input ref={fileRef} type="file" accept={ACCEPT} hidden onChange={choose} tabIndex={-1} />
        </div>
        <div className="min-w-48 flex-1">
          <TextField
            label={t('admin.emojis.name')}
            value={name}
            maxLength={32}
            spellCheck={false}
            autoComplete="off"
            hint={t('admin.emojis.nameRule')}
            error={nameError}
            onChange={(e) => setName(e.target.value.toLowerCase())}
          />
        </div>
        <Button type="submit" busy={busy} disabled={full || !file || !validEmojiName(name) || error?.field === 'file'}>
          {t('admin.emojis.add')}
        </Button>
      </form>
      {error && error.field !== 'name' && <Alert>{error.text}</Alert>}
      {full && <Alert tone="info">{t('admin.emojis.full', { max: MAX_EMOJIS })}</Alert>}
    </Section>
  )
}

function RenameDialog({ emoji, onClose }: { emoji: CustomEmoji; onClose: () => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState(emoji.name)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!validEmojiName(name) || name === emoji.name) return
    setBusy(true)
    setError(null)
    try {
      await renameEmoji(emoji.id, name)
      onClose()
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }
  return (
    <Dialog
      title={t('admin.emojis.renameTitle', { name: emoji.name })}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="emoji-rename" busy={busy} disabled={!validEmojiName(name) || name === emoji.name}>
            {t('ui.save')}
          </Button>
        </>
      }
    >
      <form id="emoji-rename" onSubmit={(e) => void submit(e)} className="flex flex-col gap-3">
        <TextField
          label={t('admin.emojis.name')}
          value={name}
          maxLength={32}
          spellCheck={false}
          autoComplete="off"
          hint={t('admin.emojis.nameRule')}
          error={error ?? (name && !validEmojiName(name) ? t('admin.emojis.nameRule') : null)}
          onChange={(e) => setName(e.target.value.toLowerCase())}
          data-autofocus
        />
      </form>
    </Dialog>
  )
}

export function EmojisPage() {
  const { t } = useTranslation()
  const emojis = useRealtime((s) => s.emojis)
  const [renaming, setRenaming] = useState<CustomEmoji | null>(null)
  const [deleting, setDeleting] = useState<CustomEmoji | null>(null)
  const list = Object.values(emojis).sort((a, b) => a.name.localeCompare(b.name))
  return (
    <SectionGuard section="emojis">
      <AdminPage title={t('admin.sections.emojis')} description={t('admin.emojis.description')}>
        <UploadForm count={list.length} />
        <Section title={t('admin.emojis.list', { count: list.length, max: MAX_EMOJIS })}>
          {list.length === 0 ? (
            <EmptyState icon="smile" title={t('admin.emojis.empty')} />
          ) : (
            <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {list.map((e) => (
                <li key={e.id} className="flex items-center gap-3 rounded-md border border-border bg-surface-2 px-3 py-2">
                  <img src={e.url} alt="" className="h-8 w-8 shrink-0 object-contain" loading="lazy" />
                  <span className="min-w-0 flex-1 truncate font-mono text-sm">:{e.name}:</span>
                  <IconButton icon="edit" size="sm" label={t('admin.emojis.rename', { name: e.name })} onClick={() => setRenaming(e)} />
                  <IconButton icon="trash" size="sm" label={t('admin.emojis.delete', { name: e.name })} onClick={() => setDeleting(e)} />
                </li>
              ))}
            </ul>
          )}
        </Section>
      </AdminPage>
      {renaming && <RenameDialog emoji={renaming} onClose={() => setRenaming(null)} />}
      {deleting && (
        <ConfirmDialog
          title={t('admin.emojis.deleteTitle', { name: deleting.name })}
          message={t('admin.emojis.deleteText')}
          confirmLabel={t('ui.delete')}
          onConfirm={async () => {
            await deleteEmoji(deleting.id)
            toast('admin.emojis.deleted', 'success', { name: deleting.name })
          }}
          onClose={() => setDeleting(null)}
        />
      )}
    </SectionGuard>
  )
}
