// Recordings of the Podcaster app (members with the recordings permission):
// listen to the mixed file, download it or the single tracks, rename,
// delete, and stop recordings that are running.

import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { deleteRecording, listRecordings, renameRecording, stopRecording, type Recording } from '../../api/apps'
import { isApiError } from '../../api/errors'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { Icon, type IconName } from '../../components/icons'
import { Alert, Button, IconButton, Spinner, Tag, TextField } from '../../components/ui'
import { formatBytes, formatDateTime } from '../../lib/format'
import { apiErrorText } from '../../i18n'
import { formatClock, MAX_TITLE, recordingSize, recordingTitle } from '../../features/apps/podcaster/settings'
import { usePodcaster } from '../../features/apps/podcaster/store'
import { useNow } from '../../features/apps/podcaster/useNow'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { AdminPage, SectionGuard } from './AdminLayout'

const QUERY_KEY = ['podcaster', 'recordings']
/** Download links are signed for one to two hours. */
const STALE = 30 * 60_000

export function RecordingsPage() {
  return (
    <SectionGuard section="recordings">
      <Recordings />
    </SectionGuard>
  )
}

function Recordings() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const listVersion = usePodcaster((s) => s.listVersion)
  const [renaming, setRenaming] = useState<Recording | null>(null)
  const [deleting, setDeleting] = useState<Recording | null>(null)
  const query = useInfiniteQuery({
    queryKey: QUERY_KEY,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => listRecordings(pageParam),
    getNextPageParam: (last) => (last.has_more ? last.recordings[last.recordings.length - 1]?.id : undefined),
    staleTime: STALE,
  })
  useEffect(() => {
    if (listVersion > 0) void queryClient.invalidateQueries({ queryKey: QUERY_KEY })
  }, [listVersion, queryClient])
  const recordings = query.data?.pages.flatMap((p) => p.recordings) ?? []
  const refresh = () => void queryClient.invalidateQueries({ queryKey: QUERY_KEY })

  return (
    <AdminPage title={t('apps.podcaster.page.title')} description={t('apps.podcaster.page.description')}>
      {query.isPending && (
        <div className="flex justify-center p-6 text-muted">
          <Spinner label={t('app.loading')} />
        </div>
      )}
      {query.isError && <Alert>{apiErrorText(query.error)}</Alert>}
      {query.isSuccess && recordings.length === 0 && (
        <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed border-border p-8 text-center text-sm text-muted">
          <Icon name="podcast" size={32} className="text-faint" />
          <p>{t('apps.podcaster.page.empty')}</p>
        </div>
      )}
      {recordings.length > 0 && (
        <ul className="flex flex-col gap-3" aria-label={t('apps.podcaster.page.title')}>
          {recordings.map((rec) => (
            <RecordingItem key={rec.id} rec={rec} onRename={() => setRenaming(rec)} onDelete={() => setDeleting(rec)} onChanged={refresh} />
          ))}
        </ul>
      )}
      {query.hasNextPage && (
        <div className="flex justify-center">
          <Button variant="secondary" busy={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
            {t('apps.podcaster.page.more')}
          </Button>
        </div>
      )}
      {renaming && <RenameDialog rec={renaming} onClose={() => setRenaming(null)} onDone={refresh} />}
      {deleting && (
        <ConfirmDialog
          title={t('apps.podcaster.page.deleteTitle')}
          message={t('apps.podcaster.page.deleteText', { name: recordingTitle(deleting) })}
          confirmLabel={t('apps.podcaster.page.delete')}
          onConfirm={async () => {
            await deleteRecording(deleting.id)
            toast('apps.podcaster.page.deleted', 'success')
            refresh()
          }}
          onClose={() => setDeleting(null)}
        />
      )}
    </AdminPage>
  )
}

const STATUS_TONES = { recording: 'danger', processing: 'warning', ready: 'success', failed: 'danger' } as const

function RecordingItem({ rec, onRename, onDelete, onChanged }: { rec: Recording; onRename: () => void; onDelete: () => void; onChanged: () => void }) {
  const { t, i18n } = useTranslation()
  const users = useRealtime((s) => s.users)
  const running = rec.status === 'recording'
  const now = useNow(running)
  const [stopping, setStopping] = useState(false)
  const duration = running ? Math.max(0, now - Date.parse(rec.started_at)) : rec.duration_ms
  const finished = rec.status === 'ready' || rec.status === 'failed'
  const size = recordingSize(rec)
  const starter = rec.started_by ? users[rec.started_by] : undefined

  const stop = async () => {
    setStopping(true)
    try {
      await stopRecording(rec.id)
      onChanged()
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setStopping(false)
    }
  }

  return (
    <li className={`flex flex-col gap-3 rounded-lg border bg-surface p-4 ${running ? 'border-danger/50' : 'border-border'}`}>
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="truncate font-semibold">{recordingTitle(rec)}</h3>
            <Tag tone={STATUS_TONES[rec.status]}>
              {running && <span className="mr-1 inline-block h-1.5 w-1.5 animate-pulse rounded-full bg-current align-middle" aria-hidden="true" />}
              {t(`apps.podcaster.status.${rec.status}`)}
            </Tag>
          </div>
          <p className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted">
            <span className="inline-flex items-center gap-1">
              <Icon name="volume" size={12} />
              {rec.channel_name}
            </span>
            <span>{formatDateTime(rec.started_at, i18n.language)}</span>
            <span className="font-mono tabular-nums">{formatClock(duration)}</span>
            {rec.started_by && <span>{t('apps.podcaster.startedBy', { name: displayName(starter) })}</span>}
            {size > 0 && <span>{formatBytes(size, i18n.language)}</span>}
          </p>
          {rec.tracks.length > 0 && (
            <p className="mt-1 text-xs text-muted">
              {t('apps.podcaster.page.speakers', { count: rec.tracks.length })}: <span className="text-text">{rec.tracks.map((tr) => tr.name).join(', ')}</span>
            </p>
          )}
          {finished && rec.stop_reason && rec.stop_reason !== 'stopped' && (
            <p className="mt-1 text-xs text-muted">{t(`apps.podcaster.page.reason.${rec.stop_reason}`)}</p>
          )}
        </div>
        <div className="flex shrink-0 items-center gap-1">
          {running && (
            <Button variant="danger" className="px-3 py-1.5" busy={stopping} onClick={() => void stop()}>
              <Icon name="record" size={14} />
              {t('apps.podcaster.stop')}
            </Button>
          )}
          <IconButton icon="edit" label={t('apps.podcaster.page.rename')} onClick={onRename} />
          <IconButton icon="trash" label={t('apps.podcaster.page.delete')} disabled={!finished} onClick={onDelete} />
        </div>
      </div>

      {rec.status === 'processing' && (
        <p className="flex items-center gap-2 text-sm text-muted">
          <Spinner label="" />
          {t('apps.podcaster.page.processing')}
        </p>
      )}
      {rec.status === 'failed' && <Alert>{t('apps.podcaster.page.failed')}</Alert>}
      {rec.status === 'ready' && rec.tracks.length === 0 && <Alert tone="info">{t('apps.podcaster.page.silent')}</Alert>}
      {rec.status === 'ready' && rec.tracks.length > 0 && (
        <div className="flex flex-col gap-2">
          {rec.mix && (
            <audio
              controls
              preload="none"
              src={rec.mix.url}
              className="h-10 w-full"
              aria-label={t('apps.podcaster.page.listen', { name: recordingTitle(rec) })}
            />
          )}
          {!rec.mix && rec.mix_error && <Alert tone="warning">{t(`apps.podcaster.page.mixError.${rec.mix_error}`)}</Alert>}
          <div className="flex flex-wrap gap-2">
            {rec.mix && (
              <DownloadLink href={rec.mix.url} icon="download" label={t('apps.podcaster.page.downloadMix')} size={formatBytes(rec.mix.size, i18n.language)} />
            )}
            {rec.archive && (
              <DownloadLink
                href={rec.archive.url}
                icon="archive"
                label={t('apps.podcaster.page.downloadTracks')}
                size={formatBytes(rec.archive.size, i18n.language)}
              />
            )}
          </div>
        </div>
      )}
    </li>
  )
}

function DownloadLink({ href, icon, label, size }: { href: string; icon: IconName; label: string; size: string }) {
  return (
    <a href={href} download className="inline-flex items-center gap-2 rounded-md bg-surface-3 px-3 py-1.5 text-sm font-medium text-text hover:bg-border">
      <Icon name={icon} size={16} />
      {label}
      <span className="text-xs font-normal text-muted">{size}</span>
    </a>
  )
}

function RenameDialog({ rec, onClose, onDone }: { rec: Recording; onClose: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const [title, setTitle] = useState(rec.title ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await renameRecording(rec.id, title)
      onDone()
      onClose()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }
  return (
    <Dialog
      title={t('apps.podcaster.page.rename')}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="podcaster-rename" busy={busy}>
            {t('ui.save')}
          </Button>
        </>
      }
    >
      <form id="podcaster-rename" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField
          label={t('apps.podcaster.titleLabel')}
          hint={t('apps.podcaster.page.renameHint')}
          value={title}
          maxLength={MAX_TITLE}
          placeholder={rec.channel_name}
          error={error?.field === 'title' ? error.text : null}
          onChange={(e) => setTitle(e.target.value)}
          data-autofocus
        />
        {error && error.field !== 'title' && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}
