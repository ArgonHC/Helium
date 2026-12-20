// Branding: the server's own icon (replaces the Helium logo everywhere in
// the app, on the sign-in page and in the browser tab) and the banners at
// the top of the dashboard.

import { useEffect, useMemo, useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { updateServerSettings } from '../../api/admin'
import { createBanner, deleteBanner, orderBanners, removeServerIcon, replaceBannerImage, setServerIcon, updateBanner, type BannerInput } from '../../api/branding'
import { isApiError } from '../../api/errors'
import type { Banner } from '../../api/types'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Section, SelectField, TextArea } from '../../components/form'
import { Icon } from '../../components/icons'
import { ServerIcon } from '../../components/ServerIcon'
import { Alert, Button, EmptyState, IconButton, Logo, TextField } from '../../components/ui'
import { BannerSlider } from '../../features/home/BannerSlider'
import { validBannerLink } from '../../features/home/banners'
import { apiErrorText } from '../../i18n'
import { useBanners } from '../../stores/banners'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const ACCEPT = 'image/png,image/jpeg,image/gif,image/webp'
const MAX_ICON_BYTES = 5 * 1024 * 1024
const MAX_BANNER_BYTES = 15 * 1024 * 1024
/** Must match MaxBanners on the server. */
const MAX_BANNERS = 10
const MAX_TITLE = 80
const MAX_TEXT = 200
const INTERVALS = [0, 4, 6, 8, 10, 15, 20, 30, 60]

/** A local preview URL for a chosen file, revoked when it changes. */
function useObjectUrl(file: File | null): string | null {
  const url = useMemo(() => (file ? URL.createObjectURL(file) : null), [file])
  useEffect(
    () => () => {
      if (url) URL.revokeObjectURL(url)
    },
    [url],
  )
  return url
}

function IconSection() {
  const { t } = useTranslation()
  const server = useRealtime((s) => s.server)
  const iconUrl = server?.icon_url ?? null
  const fileRef = useRef<HTMLInputElement>(null)
  const [pending, setPending] = useState<File | null>(null)
  const preview = useObjectUrl(pending)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [confirmRemove, setConfirmRemove] = useState(false)

  const choose = async (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0] ?? null
    e.target.value = ''
    if (!f) return
    if (f.size > MAX_ICON_BYTES) {
      setError(t('admin.branding.iconTooLarge'))
      return
    }
    setError(null)
    setPending(f)
    setBusy(true)
    try {
      await setServerIcon(f, f.name)
      toast('admin.branding.iconSaved', 'success')
    } catch (err) {
      setError(apiErrorText(err))
    } finally {
      setBusy(false)
      setPending(null)
    }
  }

  const shown = preview ?? iconUrl
  const name = server?.name ?? 'Helium'
  return (
    <Section title={t('admin.branding.icon')} description={t('admin.branding.iconHint')}>
      <div className="flex flex-wrap items-center gap-6">
        <div className="flex h-28 w-28 shrink-0 items-center justify-center rounded-xl border border-border bg-surface-2">
          <ServerIcon url={shown} size={80} />
        </div>
        <div className="flex min-w-0 flex-col gap-3">
          <p className="text-xs font-semibold tracking-wide text-muted uppercase">{t('admin.branding.preview')}</p>
          <div className="flex flex-wrap items-center gap-3">
            <span className="flex h-10 w-56 items-center gap-2 rounded-md border border-border bg-surface-2 px-3 text-sm font-semibold">
              <ServerIcon url={shown} size={20} />
              <span className="truncate">{name}</span>
              <Icon name="chevronDown" size={14} className="ml-auto text-muted" />
            </span>
            <span className="flex h-8 max-w-48 items-center gap-2 rounded-t-md border border-b-0 border-border bg-surface-2 px-3 text-xs text-muted">
              <ServerIcon url={shown} size={16} />
              <span className="truncate">{name}</span>
            </span>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="secondary" busy={busy} onClick={() => fileRef.current?.click()}>
              <Icon name="upload" size={16} />
              {iconUrl ? t('admin.branding.replaceIcon') : t('admin.branding.uploadIcon')}
            </Button>
            {iconUrl && (
              <Button variant="ghost" disabled={busy} onClick={() => setConfirmRemove(true)}>
                <Logo size={16} />
                {t('admin.branding.restoreLogo')}
              </Button>
            )}
          </div>
          <input ref={fileRef} type="file" accept={ACCEPT} hidden tabIndex={-1} onChange={(e) => void choose(e)} />
        </div>
      </div>
      {error && <Alert>{error}</Alert>}
      {confirmRemove && (
        <ConfirmDialog
          title={t('admin.branding.restoreTitle')}
          message={t('admin.branding.restoreText')}
          confirmLabel={t('admin.branding.restoreLogo')}
          onConfirm={async () => {
            await removeServerIcon()
            toast('admin.branding.iconRemoved', 'success')
          }}
          onClose={() => setConfirmRemove(false)}
        />
      )}
    </Section>
  )
}

function BannerDialog({ banner, onClose }: { banner: Banner | null; onClose: () => void }) {
  const { t } = useTranslation()
  const fileRef = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const preview = useObjectUrl(file)
  const [title, setTitle] = useState(banner?.title ?? '')
  const [text, setText] = useState(banner?.text ?? '')
  const [link, setLink] = useState(banner?.link_url ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)

  const choose = (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0] ?? null
    e.target.value = ''
    if (!f) return
    setError(f.size > MAX_BANNER_BYTES ? { field: 'file', text: t('admin.branding.bannerTooLarge') } : null)
    setFile(f)
  }

  const linkOk = validBannerLink(link)
  const image = preview ?? banner?.image_url ?? null
  const canSave = !!image && linkOk && error?.field !== 'file'

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!canSave) return
    const input: BannerInput = { title: title.trim(), text: text.trim(), link_url: link.trim() }
    setBusy(true)
    setError(null)
    try {
      if (!banner) {
        if (!file) throw new Error('no image')
        await createBanner(input, file, file.name)
        toast('admin.branding.bannerCreated', 'success')
      } else {
        await updateBanner(banner.id, input)
        if (file) await replaceBannerImage(banner.id, file, file.name)
        toast('admin.branding.bannerSaved', 'success')
      }
      void useBanners.getState().load().catch(() => undefined)
      onClose()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }

  const fieldError = (field: string) => (error?.field === field ? error.text : null)
  return (
    <Dialog
      title={banner ? t('admin.branding.editBanner') : t('admin.branding.addBanner')}
      onClose={onClose}
      size="lg"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="banner-form" busy={busy} disabled={!canSave}>
            {banner ? t('ui.save') : t('admin.branding.add')}
          </Button>
        </>
      }
    >
      <form id="banner-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <div className="flex flex-col gap-1.5">
          <button
            type="button"
            onClick={() => fileRef.current?.click()}
            aria-label={image ? t('admin.branding.replaceImage') : t('admin.branding.chooseImage')}
            className="group relative flex aspect-[3/1] w-full items-center justify-center overflow-hidden rounded-lg border border-dashed border-border bg-surface-2 text-sm text-muted hover:border-accent"
            data-autofocus
          >
            {image ? (
              <>
                <img src={image} alt="" className="absolute inset-0 h-full w-full object-cover" />
                <span className="relative flex items-center gap-2 rounded-full bg-black/55 px-3 py-1.5 text-xs text-white opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100">
                  <Icon name="upload" size={14} />
                  {t('admin.branding.replaceImage')}
                </span>
              </>
            ) : (
              <span className="flex flex-col items-center gap-2">
                <Icon name="image" size={28} />
                {t('admin.branding.chooseImage')}
              </span>
            )}
          </button>
          <input ref={fileRef} type="file" accept={ACCEPT} hidden tabIndex={-1} onChange={choose} />
          <p className={`text-xs ${fieldError('file') ? 'text-danger' : 'text-muted'}`}>{fieldError('file') ?? t('admin.branding.bannerHint')}</p>
        </div>
        <TextField
          label={t('admin.branding.title')}
          value={title}
          maxLength={MAX_TITLE}
          hint={t('admin.branding.optional')}
          error={fieldError('title')}
          onChange={(e) => setTitle(e.target.value)}
        />
        <TextArea
          label={t('admin.branding.text')}
          value={text}
          rows={2}
          maxLength={MAX_TEXT}
          hint={t('admin.branding.optional')}
          error={fieldError('text')}
          onChange={(e) => setText(e.target.value)}
        />
        <TextField
          label={t('admin.branding.link')}
          value={link}
          maxLength={2048}
          spellCheck={false}
          autoComplete="off"
          placeholder="https://… · /events"
          hint={t('admin.branding.linkHint')}
          error={fieldError('link_url') ?? (linkOk ? null : t('admin.branding.linkInvalid'))}
          onChange={(e) => setLink(e.target.value)}
        />
        {error && !['file', 'title', 'text', 'link_url'].includes(error.field ?? '') && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

function BannersSection() {
  const { t } = useTranslation()
  const banners = useBanners((s) => s.banners)
  const interval = useBanners((s) => s.intervalSeconds)
  const loaded = useBanners((s) => s.loadedAt > 0)
  const [editing, setEditing] = useState<Banner | 'new' | null>(null)
  const [deleting, setDeleting] = useState<Banner | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    useBanners
      .getState()
      .load()
      .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
  }, [])

  const move = async (from: number, to: number) => {
    const ids = banners.map((b) => b.id)
    const [id] = ids.splice(from, 1)
    ids.splice(to, 0, id)
    setBusy(true)
    try {
      useBanners.getState().apply(await orderBanners(ids))
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  const saveInterval = async (value: string) => {
    try {
      await updateServerSettings({ 'dashboard.banner_interval_seconds': Number(value) })
      useBanners.setState({ intervalSeconds: Number(value) })
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    }
  }

  const full = banners.length >= MAX_BANNERS
  return (
    <Section
      title={t('admin.branding.banners', { count: banners.length, max: MAX_BANNERS })}
      description={t('admin.branding.bannersHint')}
      actions={
        <Button onClick={() => setEditing('new')} disabled={full}>
          <Icon name="plus" size={16} />
          {t('admin.branding.addBanner')}
        </Button>
      }
    >
      {full && <Alert tone="info">{t('admin.branding.full', { max: MAX_BANNERS })}</Alert>}
      {loaded && banners.length === 0 ? (
        <EmptyState icon="image" title={t('admin.branding.empty')}>
          {t('admin.branding.emptyHint')}
        </EmptyState>
      ) : (
        <ol className="flex flex-col gap-2">
          {banners.map((b, i) => (
            <li key={b.id} className="flex flex-wrap items-center gap-3 rounded-md border border-border bg-surface-2 p-2 sm:flex-nowrap">
              <img src={b.image_url} alt="" className="aspect-[3/1] w-40 shrink-0 rounded object-cover" loading="lazy" />
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">{b.title ?? <span className="text-muted italic">{t('admin.branding.noTitle')}</span>}</p>
                {b.text && <p className="truncate text-xs text-muted">{b.text}</p>}
                {b.link_url && (
                  <p className="mt-0.5 flex min-w-0 items-center gap-1 text-xs text-accent">
                    <Icon name={b.link_url.startsWith('/') ? 'chevronRight' : 'external'} size={12} className="shrink-0" />
                    <span className="truncate">{b.link_url}</span>
                  </p>
                )}
              </div>
              <div className="ml-auto flex shrink-0 items-center gap-0.5">
                <IconButton icon="arrowUp" size="sm" label={t('admin.branding.moveUp')} disabled={busy || i === 0} onClick={() => void move(i, i - 1)} />
                <IconButton
                  icon="arrowDown"
                  size="sm"
                  label={t('admin.branding.moveDown')}
                  disabled={busy || i === banners.length - 1}
                  onClick={() => void move(i, i + 1)}
                />
                <IconButton icon="edit" size="sm" label={t('admin.branding.editBanner')} onClick={() => setEditing(b)} />
                <IconButton icon="trash" size="sm" label={t('admin.branding.deleteBanner')} onClick={() => setDeleting(b)} />
              </div>
            </li>
          ))}
        </ol>
      )}
      {banners.length > 1 && (
        <SelectField
          className="max-w-xs"
          label={t('admin.branding.interval')}
          value={String(interval)}
          onChange={(e) => void saveInterval(e.target.value)}
          options={INTERVALS.map((s) => ({ value: String(s), label: s === 0 ? t('admin.branding.intervalOff') : t('admin.branding.intervalEvery', { count: s }) }))}
          hint={t('admin.branding.intervalHint')}
        />
      )}
      {banners.length > 0 && (
        <div className="flex flex-col gap-1.5">
          <p className="text-xs font-semibold tracking-wide text-muted uppercase">{t('admin.branding.preview')}</p>
          <BannerSlider />
        </div>
      )}
      {editing && <BannerDialog banner={editing === 'new' ? null : editing} onClose={() => setEditing(null)} />}
      {deleting && (
        <ConfirmDialog
          title={t('admin.branding.deleteTitle')}
          message={t('admin.branding.deleteText')}
          confirmLabel={t('ui.delete')}
          onConfirm={async () => {
            await deleteBanner(deleting.id)
            void useBanners.getState().load().catch(() => undefined)
            toast('admin.branding.bannerDeleted', 'success')
          }}
          onClose={() => setDeleting(null)}
        />
      )}
    </Section>
  )
}

export function BrandingPage() {
  const { t } = useTranslation()
  return (
    <SectionGuard section="branding">
      <AdminPage title={t('admin.sections.branding')} description={t('admin.branding.description')}>
        <IconSection />
        <BannersSection />
      </AdminPage>
    </SectionGuard>
  )
}
