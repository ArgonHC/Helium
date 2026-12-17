// Dialogs for server events: the create/edit form and the details view with
// RSVP buttons, participants, editing and deleting.

import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { createEvent, deleteEvent, setRSVP, updateEvent, type EventInput } from '../../api/events'
import { isApiError } from '../../api/errors'
import type { EventView, RSVPStatus } from '../../api/types'
import { ConfirmDialog, Dialog } from '../../components/Dialog'
import { SelectField, TextArea } from '../../components/form'
import { Icon } from '../../components/icons'
import { Markdown } from '../../components/Markdown'
import { Alert, Button, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { useEvents } from '../../stores/events'
import { displayName, useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { UserAvatar } from '../users/UserAvatar'
import { decodeCustomEmojis, emojiByName, encodeCustomEmojis } from '../emoji/custom'
import { canEditEvent } from './access'
import { defaultStart, eventEnd, fromLocalInput, ownRSVP, REMIND_OPTIONS, rsvpGroups, toLocalInput } from './calendar'
import { EventTime } from './EventTime'

const DESCRIPTION_MAX = 2000

export function EventFormDialog({
  event,
  day,
  onClose,
  onSaved,
}: {
  event?: EventView
  day?: Date | null
  onClose: () => void
  onSaved?: (e: EventView) => void
}) {
  const { t } = useTranslation()
  const channels = useRealtime((s) => s.channels)
  const [title, setTitle] = useState(event?.title ?? '')
  const [description, setDescription] = useState(() => decodeCustomEmojis(event?.description ?? '', (id) => useRealtime.getState().emojis[id]))
  const [location, setLocation] = useState(event?.location ?? '')
  const [channelId, setChannelId] = useState(event?.channel_id ?? '')
  const [start, setStart] = useState(() => toLocalInput(event ? new Date(event.starts_at) : defaultStart(day ?? null, new Date())))
  const [end, setEnd] = useState(() => (event?.ends_at ? toLocalInput(new Date(event.ends_at)) : ''))
  const [remind, setRemind] = useState(String(event?.remind_minutes ?? 15))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<{ field?: string; text: string } | null>(null)

  const startDate = fromLocalInput(start)
  const endDate = end ? fromLocalInput(end) : null
  const endInvalid = !!end && (!endDate || !startDate || endDate <= startDate)
  const valid = title.trim().length > 0 && !!startDate && !endInvalid

  const textChannels = Object.values(channels)
    .filter((c) => c.kind === 'text' || c.kind === 'voice')
    .sort((a, b) => a.position - b.position || a.name.localeCompare(b.name))

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!valid || !startDate) return
    const input: EventInput = {
      title: title.trim(),
      description: encodeCustomEmojis(description.trim(), emojiByName(useRealtime.getState().emojis)),
      location: location.trim() || null,
      channel_id: channelId || null,
      starts_at: startDate.toISOString(),
      ends_at: endDate ? endDate.toISOString() : null,
      remind_minutes: Number(remind),
    }
    setBusy(true)
    setError(null)
    try {
      const saved = event ? await updateEvent(event.id, input) : await createEvent(input)
      useEvents.getState().upsert(saved)
      toast(event ? 'events.updated' : 'events.created', 'success', { title: saved.title })
      onSaved?.(saved)
      onClose()
    } catch (err) {
      setError({ field: isApiError(err) ? err.field : undefined, text: apiErrorText(err) })
      setBusy(false)
    }
  }

  const fieldError = (field: string) => (error?.field === field ? error.text : null)
  return (
    <Dialog
      title={event ? t('events.editTitle') : t('events.createTitle')}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="event-form" busy={busy} disabled={!valid}>
            {event ? t('ui.save') : t('events.create')}
          </Button>
        </>
      }
    >
      <form id="event-form" onSubmit={(e) => void submit(e)} className="flex flex-col gap-4">
        <TextField
          label={t('events.fields.title')}
          value={title}
          maxLength={100}
          required
          error={fieldError('title')}
          onChange={(e) => setTitle(e.target.value)}
          data-autofocus
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('events.fields.start')}
            type="datetime-local"
            value={start}
            required
            error={fieldError('starts_at')}
            onChange={(e) => setStart(e.target.value)}
          />
          <TextField
            label={t('events.fields.end')}
            type="datetime-local"
            value={end}
            min={start}
            hint={t('events.fields.endHint')}
            error={endInvalid ? t('events.endBeforeStart') : fieldError('ends_at')}
            onChange={(e) => setEnd(e.target.value)}
          />
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('events.fields.location')}
            value={location}
            maxLength={200}
            placeholder={t('events.fields.locationPlaceholder')}
            error={fieldError('location')}
            onChange={(e) => setLocation(e.target.value)}
          />
          <SelectField
            label={t('events.fields.channel')}
            hint={t('events.fields.channelHint')}
            value={channelId}
            error={fieldError('channel_id')}
            onChange={(e) => setChannelId(e.target.value)}
            options={[
              { value: '', label: t('events.everyone') },
              ...textChannels.map((c) => ({ value: c.id, label: c.kind === 'voice' ? `🔊 ${c.name}` : `# ${c.name}` })),
            ]}
          />
        </div>
        <SelectField
          label={t('events.fields.reminder')}
          value={remind}
          onChange={(e) => setRemind(e.target.value)}
          options={REMIND_OPTIONS.map((m) => ({ value: String(m), label: t(`events.remind.${m}`) }))}
        />
        <TextArea
          label={t('events.fields.description')}
          value={description}
          maxLength={DESCRIPTION_MAX}
          rows={4}
          error={fieldError('description')}
          onChange={(e) => setDescription(e.target.value)}
        />
        {error && !['title', 'starts_at', 'ends_at', 'location', 'channel_id', 'description'].includes(error.field ?? '') && <Alert>{error.text}</Alert>}
      </form>
    </Dialog>
  )
}

const RSVP_ORDER: RSVPStatus[] = ['going', 'maybe', 'declined']
const RSVP_ICONS = { going: 'check', maybe: 'info', declined: 'close' } as const

export function EventDetailsDialog({ event, onClose }: { event: EventView; onClose: () => void }) {
  const { t } = useTranslation()
  const selfId = useRealtime((s) => s.selfId)
  const users = useRealtime((s) => s.users)
  const channel = useRealtime((s) => (event.channel_id ? s.channels[event.channel_id] : undefined))
  const emojis = useRealtime((s) => s.emojis)
  const canEdit = useRealtime((s) => canEditEvent(s, event))
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  // Buttons stay enabled while saving: disabling them would drop the focus
  // out of the dialog (and Escape with it).
  const [busy, setBusy] = useState(false)
  const own = ownRSVP(event, selfId)
  const groups = rsvpGroups(event)
  const [openedAt] = useState(() => Date.now())
  const ended = eventEnd(event).getTime() < openedAt

  const answer = async (status: RSVPStatus) => {
    if (busy) return
    setBusy(true)
    try {
      useEvents.getState().upsert(await setRSVP(event.id, own === status ? null : status))
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setBusy(false)
    }
  }

  if (editing) return <EventFormDialog event={event} onClose={() => setEditing(false)} />
  return (
    <>
      <Dialog
        title={event.title}
        onClose={onClose}
        footer={
          canEdit ? (
            <>
              <Button variant="ghost" onClick={() => setDeleting(true)}>
                <Icon name="trash" size={16} />
                {t('ui.delete')}
              </Button>
              <Button variant="secondary" onClick={() => setEditing(true)}>
                <Icon name="edit" size={16} />
                {t('events.edit')}
              </Button>
            </>
          ) : undefined
        }
      >
        <div className="flex flex-col gap-4 text-sm">
          <div className="flex flex-col gap-1.5 text-muted">
            <p className="flex items-center gap-2">
              <Icon name="calendar" size={16} className="shrink-0" />
              <EventTime event={event} />
            </p>
            {event.location && (
              <p className="flex items-center gap-2">
                <Icon name="mapPin" size={16} className="shrink-0" />
                <span className="break-words">{event.location}</span>
              </p>
            )}
            {channel && (
              <p className="flex items-center gap-2">
                <Icon name={channel.kind === 'voice' ? 'volume' : 'hash'} size={16} className="shrink-0" />
                <Link to={`/channels/${channel.id}`} onClick={onClose} className="text-accent hover:underline">
                  {channel.name}
                </Link>
              </p>
            )}
          </div>
          {event.description && <Markdown source={event.description} resolveEmoji={(id) => emojis[id]} className="rounded-md bg-surface-2 p-3" />}
          {!ended && (
            <div role="group" aria-label={t('events.yourAnswer')} className="flex flex-wrap gap-2">
              {RSVP_ORDER.map((s) => (
                <Button key={s} variant={own === s ? 'primary' : 'secondary'} aria-pressed={own === s} onClick={() => void answer(s)}>
                  <Icon name={RSVP_ICONS[s]} size={16} />
                  {t(`events.rsvp.${s}`)}
                </Button>
              ))}
            </div>
          )}
          {RSVP_ORDER.map((s) =>
            groups[s].length > 0 ? (
              <section key={s} aria-label={t(`events.rsvpList.${s}`, { count: groups[s].length })}>
                <h3 className="mb-1.5 text-xs font-semibold text-muted">{t(`events.rsvpList.${s}`, { count: groups[s].length })}</h3>
                <ul className="flex flex-wrap gap-2">
                  {groups[s].map((id) => (
                    <li key={id} className="flex items-center gap-1.5 rounded-full bg-surface-2 py-0.5 pr-2.5 pl-0.5">
                      <UserAvatar name={displayName(users[id])} url={users[id]?.avatar_url} size={22} />
                      <span className="text-xs">{displayName(users[id])}</span>
                    </li>
                  ))}
                </ul>
              </section>
            ) : null,
          )}
          {event.created_by && <p className="text-xs text-faint">{t('events.createdBy', { name: displayName(users[event.created_by]) })}</p>}
        </div>
      </Dialog>
      {deleting && (
        <ConfirmDialog
          title={t('events.deleteTitle', { title: event.title })}
          message={t('events.deleteText')}
          confirmLabel={t('ui.delete')}
          onConfirm={async () => {
            await deleteEvent(event.id)
            useEvents.getState().remove(event.id)
            toast('events.deleted', 'success', { title: event.title })
            onClose()
          }}
          onClose={() => setDeleting(false)}
        />
      )}
    </>
  )
}
