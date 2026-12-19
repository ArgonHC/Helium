// Sound library (manage permission): upload sounds with a name, an emoji
// and a volume, preview, edit and delete them. Shown in a dialog from the
// soundboard and on the app's admin page.

import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { createSound, deleteSound, updateSound, type Sound, type SoundFields } from '../../../api/apps'
import { ConfirmDialog, Dialog } from '../../../components/Dialog'
import { Slider } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Alert, Button, IconButton, Spinner, TextField } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { formatBytes } from '../../../lib/format'
import { toast } from '../../../stores/toasts'
import { EmojiPicker } from '../../emoji/EmojiPicker'
import { useApp, useAppAllowed } from '../apps'
import {
  DEFAULT_SOUND_VOLUME,
  formatSoundDuration,
  MAX_SOUND_BYTES,
  MAX_SOUND_NAME,
  MAX_SOUNDS,
  SOUND_ACCEPT,
  SOUND_MANAGE,
  SOUNDBOARD_APP,
  soundNameFromFile,
} from './settings'
import { ensureSounds, previewSound, reloadSounds, useSoundboard, useSoundboardSettings } from './store'

function EmojiButton({ value, onChange }: { value: string | null; onChange: (emoji: string | null) => void }) {
  const { t } = useTranslation()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-xs font-semibold tracking-wide text-muted uppercase">{t('apps.soundboard.library.emoji')}</span>
      <div className="flex items-center gap-1">
        <button
          type="button"
          aria-haspopup="dialog"
          aria-label={value ? t('apps.soundboard.library.emojiChange', { emoji: value }) : t('apps.soundboard.library.emojiPick')}
          title={value ? t('apps.soundboard.library.emojiChange', { emoji: value }) : t('apps.soundboard.library.emojiPick')}
          onClick={(e) => setAnchor(anchor ? null : e.currentTarget)}
          className="font-emoji flex h-9 w-12 items-center justify-center rounded-md border border-border bg-surface-2 text-xl leading-none hover:border-accent"
        >
          {value ?? <Icon name="smile" size={18} className="text-muted" />}
        </button>
        {value && <IconButton icon="close" size="sm" label={t('apps.soundboard.library.emojiRemove')} onClick={() => onChange(null)} />}
      </div>
      {anchor && (
        <EmojiPicker
          anchor={anchor}
          label={t('apps.soundboard.library.emojiPick')}
          allowCustom={false}
          onSelect={(emoji) => {
            onChange(emoji)
            setAnchor(null)
          }}
          onClose={() => setAnchor(null)}
        />
      )}
    </div>
  )
}

function UploadForm({ count }: { count: number }) {
  const { t, i18n } = useTranslation()
  const settings = useSoundboardSettings()
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [fields, setFields] = useState<SoundFields>({ name: '', emoji: null, volume: DEFAULT_SOUND_VOLUME })
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState<string | null>(null)
  const full = count >= MAX_SOUNDS
  const tooLarge = !!file && file.size > MAX_SOUND_BYTES

  const choose = (f: File | null) => {
    setError(null)
    setFile(f)
    if (f) setFields((d) => ({ ...d, name: d.name.trim() ? d.name : soundNameFromFile(f.name) }))
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!file || tooLarge || !fields.name.trim() || full) return
    setError(null)
    setProgress(0)
    try {
      const sound = await createSound({ ...fields, name: fields.name.trim() }, file, file.name, (loaded, total) =>
        setProgress(total > 0 ? Math.round((loaded / total) * 100) : 0),
      )
      toast('apps.soundboard.library.added', 'success', { name: sound.name })
      setFile(null)
      setFields({ name: '', emoji: null, volume: DEFAULT_SOUND_VOLUME })
      if (input.current) input.current.value = ''
      reloadSounds()
    } catch (err) {
      setError(apiErrorText(err))
    } finally {
      setProgress(null)
    }
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-3 rounded-md border border-border bg-surface p-3">
      <div className="flex flex-wrap items-center gap-3">
        <input
          ref={input}
          type="file"
          accept={SOUND_ACCEPT}
          className="sr-only"
          tabIndex={-1}
          aria-hidden="true"
          onChange={(e) => choose(e.target.files?.[0] ?? null)}
        />
        <Button variant="secondary" disabled={full} onClick={() => input.current?.click()}>
          <Icon name="upload" size={16} />
          {t('apps.soundboard.library.choose')}
        </Button>
        <span className={`min-w-0 flex-1 truncate text-sm ${tooLarge ? 'text-danger' : 'text-muted'}`}>
          {file ? `${file.name} (${formatBytes(file.size, i18n.language)})` : t('apps.soundboard.library.noFile')}
        </span>
      </div>
      <p className="text-xs text-muted">
        {t('apps.soundboard.library.hint', {
          seconds: settings?.max_duration_seconds ?? 10,
          size: formatBytes(MAX_SOUND_BYTES, i18n.language),
        })}
      </p>
      <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
        <TextField
          label={t('apps.soundboard.library.name')}
          value={fields.name}
          maxLength={MAX_SOUND_NAME}
          onChange={(e) => setFields((d) => ({ ...d, name: e.target.value }))}
        />
        <EmojiButton value={fields.emoji} onChange={(emoji) => setFields((d) => ({ ...d, emoji }))} />
      </div>
      <Slider
        label={t('apps.soundboard.library.volume')}
        min={5}
        max={100}
        step={5}
        value={fields.volume}
        display={`${fields.volume} %`}
        onChange={(volume) => setFields((d) => ({ ...d, volume }))}
      />
      {tooLarge && <Alert tone="warning">{t('apps.soundboard.library.tooLarge', { size: formatBytes(MAX_SOUND_BYTES, i18n.language) })}</Alert>}
      {full && <Alert tone="info">{t('apps.soundboard.library.full', { max: MAX_SOUNDS })}</Alert>}
      {error && <Alert>{error}</Alert>}
      <div className="flex items-center justify-end gap-3">
        {progress !== null && <span className="text-xs text-muted tabular-nums">{progress} %</span>}
        <Button type="submit" busy={progress !== null} disabled={!file || tooLarge || !fields.name.trim() || full}>
          <Icon name="plus" size={16} />
          {t('apps.soundboard.library.add')}
        </Button>
      </div>
    </form>
  )
}

function EditSoundDialog({ sound, onClose }: { sound: Sound; onClose: () => void }) {
  const { t } = useTranslation()
  const [fields, setFields] = useState<SoundFields>({ name: sound.name, emoji: sound.emoji, volume: sound.volume })
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!fields.name.trim()) return
    setBusy(true)
    setError(null)
    try {
      await updateSound(sound.id, { ...fields, name: fields.name.trim() })
      reloadSounds()
      onClose()
    } catch (err) {
      setError(apiErrorText(err))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog
      title={t('apps.soundboard.library.editTitle', { name: sound.name })}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="sound-edit" busy={busy} disabled={!fields.name.trim()}>
            {t('ui.save')}
          </Button>
        </>
      }
    >
      <form id="sound-edit" onSubmit={submit} className="flex flex-col gap-3">
        <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
          <TextField
            label={t('apps.soundboard.library.name')}
            value={fields.name}
            maxLength={MAX_SOUND_NAME}
            autoFocus
            onChange={(e) => setFields((d) => ({ ...d, name: e.target.value }))}
          />
          <EmojiButton value={fields.emoji} onChange={(emoji) => setFields((d) => ({ ...d, emoji }))} />
        </div>
        <Slider
          label={t('apps.soundboard.library.volume')}
          min={5}
          max={100}
          step={5}
          value={fields.volume}
          display={`${fields.volume} %`}
          onChange={(volume) => setFields((d) => ({ ...d, volume }))}
        />
        {error && <Alert>{error}</Alert>}
      </form>
    </Dialog>
  )
}

/** Upload and manage the server's sounds. */
export function SoundLibrary() {
  const { t, i18n } = useTranslation()
  const app = useApp(SOUNDBOARD_APP)
  const canManage = useAppAllowed(SOUNDBOARD_APP, SOUND_MANAGE)
  const sounds = useSoundboard((s) => s.sounds)
  const loadedAt = useSoundboard((s) => s.loadedAt)
  const loadFailed = useSoundboard((s) => s.loadFailed)
  const [editing, setEditing] = useState<Sound | null>(null)
  const [deleting, setDeleting] = useState<Sound | null>(null)
  const ready = !!app && canManage
  // Loads the list on first use; reloadSounds keeps it current afterwards.
  useEffect(() => {
    if (ready) ensureSounds()
  }, [ready])

  if (!app) return <Alert tone="info">{t('apps.soundboard.library.disabled')}</Alert>
  if (!canManage) return <Alert tone="info">{t('apps.soundboard.library.noPermission')}</Alert>

  const preview = (sound: Sound) => {
    previewSound(sound).catch(() => toast('apps.soundboard.previewFailed', 'error'))
  }

  return (
    <div className="flex flex-col gap-4">
      <UploadForm count={sounds.length} />
      <div className="flex items-center justify-between">
        <h3 className="text-sm font-semibold">{t('apps.soundboard.library.list')}</h3>
        <span className="text-xs text-muted">{t('apps.soundboard.library.count', { count: sounds.length, max: MAX_SOUNDS })}</span>
      </div>
      {loadedAt === 0 && !loadFailed ? (
        <Spinner label={t('app.loading')} />
      ) : loadFailed && sounds.length === 0 ? (
        <Alert>{t('apps.soundboard.loadFailed')}</Alert>
      ) : sounds.length === 0 ? (
        <p className="text-sm text-muted">{t('apps.soundboard.library.empty')}</p>
      ) : (
        <ul className="flex flex-col divide-y divide-border rounded-md border border-border">
          {sounds.map((sound) => (
            <li key={sound.id} className="flex items-center gap-3 px-3 py-2">
              <span className="font-emoji w-6 shrink-0 text-center text-lg leading-none" aria-hidden="true">
                {sound.emoji ?? <Icon name="music" size={16} className="inline text-faint" />}
              </span>
              <span className="min-w-0 flex-1 truncate text-sm font-medium">{sound.name}</span>
              <span className="shrink-0 text-xs text-muted tabular-nums">
                {t('apps.soundboard.library.meta', { duration: formatSoundDuration(sound.duration_ms, i18n.language), volume: sound.volume })}
              </span>
              <IconButton icon="headphones" size="sm" label={t('apps.soundboard.preview', { name: sound.name })} onClick={() => preview(sound)} />
              <IconButton icon="edit" size="sm" label={t('apps.soundboard.library.edit', { name: sound.name })} onClick={() => setEditing(sound)} />
              <IconButton icon="trash" size="sm" label={t('apps.soundboard.library.delete', { name: sound.name })} onClick={() => setDeleting(sound)} />
            </li>
          ))}
        </ul>
      )}
      {editing && <EditSoundDialog sound={editing} onClose={() => setEditing(null)} />}
      {deleting && (
        <ConfirmDialog
          title={t('apps.soundboard.library.deleteTitle', { name: deleting.name })}
          message={t('apps.soundboard.library.deleteText')}
          confirmLabel={t('apps.soundboard.library.deleteConfirm')}
          onConfirm={async () => {
            await deleteSound(deleting.id)
            toast('apps.soundboard.library.deleted', 'success', { name: deleting.name })
            reloadSounds()
          }}
          onClose={() => setDeleting(null)}
        />
      )}
    </div>
  )
}

export function SoundLibraryDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  return (
    <Dialog title={t('apps.soundboard.library.title')} description={t('apps.soundboard.library.description')} onClose={onClose} size="lg">
      <SoundLibrary />
    </Dialog>
  )
}
