// Events page: a month calendar, the events of a selected day or the
// upcoming events, and the dialogs to create, view and answer events.
// /events?event=<id> opens an event (links from reminders and notifications).

import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router'
import { getEvent } from '../../api/events'
import type { EventView } from '../../api/types'
import { Icon } from '../../components/icons'
import { MembersToggle } from '../../components/MembersToggle'
import { SidebarToggle } from '../../components/SidebarToggle'
import { Button, EmptyState, IconButton } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { sortEvents, upcomingEvents, useEvents } from '../../stores/events'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { canCreateEvents } from './access'
import { addDays, monthGrid, onDay, ownRSVP, sameDay } from './calendar'
import { EventDetailsDialog, EventFormDialog } from './EventDialogs'
import { EventTime } from './EventTime'

const UPCOMING_DAYS = 90
const CHIPS_PER_DAY = 3

export function EventsView() {
  const { t, i18n } = useTranslation()
  const [params, setParams] = useSearchParams()
  const events = useEvents((s) => s.events)
  const canCreate = useRealtime(canCreateEvents)
  const [month, setMonth] = useState(() => {
    const now = new Date()
    return { year: now.getFullYear(), month: now.getMonth() }
  })
  const [selected, setSelected] = useState<Date | null>(null)
  const [creating, setCreating] = useState<{ day: Date | null } | null>(null)
  const [now] = useState(() => Date.now())
  const openId = params.get('event')

  const days = useMemo(() => monthGrid(month.year, month.month), [month])

  // Load the visible weeks and the upcoming events.
  useEffect(() => {
    const from = days[0]
    const to = addDays(days[days.length - 1], 1)
    useEvents
      .getState()
      .load(from, to)
      .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
  }, [days])
  useEffect(() => {
    const start = new Date(now - 86_400_000)
    useEvents
      .getState()
      .load(start, new Date(now + UPCOMING_DAYS * 86_400_000))
      .catch(() => undefined)
  }, [now])

  // An event opened by link may lie outside the loaded ranges.
  useEffect(() => {
    if (!openId || useEvents.getState().events[openId]) return
    getEvent(openId).then(
      (e) => useEvents.getState().upsert(e),
      (err: unknown) => {
        toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
        setParams((p) => {
          p.delete('event')
          return p
        })
      },
    )
  }, [openId, setParams])

  const open = (id: string | null) =>
    setParams((p) => {
      if (id) p.set('event', id)
      else p.delete('event')
      return p
    })

  const list = Object.values(events)
  const upcoming = upcomingEvents(events, now, 20)
  const dayEvents = selected ? sortEvents(list.filter((e) => onDay(e, selected))) : []
  const opened = openId ? events[openId] : undefined
  const monthName = new Intl.DateTimeFormat(i18n.language, { month: 'long', year: 'numeric' }).format(new Date(month.year, month.month, 1))
  const weekdays = days.slice(0, 7).map((d) => new Intl.DateTimeFormat(i18n.language, { weekday: 'short' }).format(d))
  const today = new Date(now)

  const shift = (delta: number) =>
    setMonth((m) => ({ year: new Date(m.year, m.month + delta, 1).getFullYear(), month: new Date(m.year, m.month + delta, 1).getMonth() }))

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex h-12 shrink-0 items-center gap-2 border-b border-border px-4">
        <SidebarToggle />
        <Icon name="calendar" size={18} className="text-muted" />
        <h1 className="font-semibold">{t('events.title')}</h1>
        <div className="ml-auto flex items-center gap-2">
          {canCreate && (
            <Button onClick={() => setCreating({ day: selected })} className="py-1.5!">
              <Icon name="plus" size={16} />
              <span className="max-sm:sr-only">{t('events.new')}</span>
            </Button>
          )}
          <MembersToggle />
        </div>
      </header>
      <div className="flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-6xl flex-col gap-4 p-4 lg:flex-row lg:items-start">
          <section aria-label={t('events.calendar')} className="min-w-0 flex-1 rounded-xl border border-border bg-surface p-3">
            <div className="mb-3 flex items-center gap-1">
              <h2 className="flex-1 pl-1 text-base font-semibold capitalize" aria-live="polite">
                {monthName}
              </h2>
              <Button
                variant="ghost"
                className="px-2.5! py-1!"
                onClick={() => {
                  setMonth({ year: today.getFullYear(), month: today.getMonth() })
                  setSelected(today)
                }}
              >
                {t('events.today')}
              </Button>
              <IconButton icon="chevronLeft" label={t('events.previousMonth')} onClick={() => shift(-1)} />
              <IconButton icon="chevronRight" label={t('events.nextMonth')} onClick={() => shift(1)} />
            </div>
            <div className="grid grid-cols-7 gap-px overflow-hidden rounded-lg border border-border bg-border" role="grid" aria-label={monthName}>
              <div role="row" className="contents">
                {weekdays.map((w) => (
                  <div key={w} role="columnheader" className="bg-surface-2 py-1 text-center text-xs font-medium text-muted">
                    {w}
                  </div>
                ))}
              </div>
              {Array.from({ length: 6 }, (_, week) => (
                <div key={week} role="row" className="contents">
                  {days.slice(week * 7, week * 7 + 7).map((d) => {
                    const items = sortEvents(list.filter((e) => onDay(e, d)))
                    const inMonth = d.getMonth() === month.month
                    const isToday = sameDay(d, today)
                    const isSelected = !!selected && sameDay(d, selected)
                    return (
                      <div
                        key={d.toISOString()}
                        role="gridcell"
                        aria-selected={isSelected}
                        className={`flex min-h-20 min-w-0 flex-col gap-0.5 p-1 sm:min-h-24 ${inMonth ? 'bg-surface' : 'bg-surface-2/60'} ${isSelected ? 'ring-2 ring-accent ring-inset' : ''}`}
                      >
                        <button
                          type="button"
                          onClick={() => setSelected(isSelected ? null : d)}
                          aria-label={
                            new Intl.DateTimeFormat(i18n.language, { dateStyle: 'full' }).format(d) +
                            (items.length ? ` (${t('events.count', { count: items.length })})` : '')
                          }
                          className={`flex h-6 w-6 items-center justify-center self-end rounded-full text-xs tabular-nums hover:bg-surface-3 ${isToday ? 'bg-accent font-semibold text-white hover:bg-accent' : inMonth ? 'text-text' : 'text-faint'}`}
                        >
                          {d.getDate()}
                        </button>
                        {items.slice(0, CHIPS_PER_DAY).map((e) => (
                          <EventChip key={e.id} event={e} onOpen={() => open(e.id)} />
                        ))}
                        {items.length > CHIPS_PER_DAY && (
                          <button
                            type="button"
                            onClick={() => setSelected(d)}
                            className="truncate rounded px-1 text-left text-[11px] text-muted hover:bg-surface-3"
                          >
                            {t('events.more', { count: items.length - CHIPS_PER_DAY })}
                          </button>
                        )}
                      </div>
                    )
                  })}
                </div>
              ))}
            </div>
          </section>
          <section aria-labelledby="events-side" className="flex w-full flex-col gap-3 rounded-xl border border-border bg-surface p-4 lg:w-80 lg:shrink-0">
            <div className="flex items-center gap-2">
              <h2 id="events-side" className="flex-1 text-sm font-semibold">
                {selected ? new Intl.DateTimeFormat(i18n.language, { dateStyle: 'full' }).format(selected) : t('events.upcoming')}
              </h2>
              {selected && <IconButton icon="close" size="sm" label={t('events.showUpcoming')} onClick={() => setSelected(null)} />}
            </div>
            {(selected ? dayEvents : upcoming).length === 0 ? (
              <EmptyState icon="calendar" title={selected ? t('events.noneOnDay') : t('events.none')} />
            ) : (
              <ul className="flex flex-col gap-2">
                {(selected ? dayEvents : upcoming).map((e) => (
                  <li key={e.id}>
                    <EventCard event={e} onOpen={() => open(e.id)} />
                  </li>
                ))}
              </ul>
            )}
            {canCreate && selected && selected.getTime() >= new Date(today.getFullYear(), today.getMonth(), today.getDate()).getTime() && (
              <Button variant="secondary" onClick={() => setCreating({ day: selected })}>
                <Icon name="plus" size={16} />
                {t('events.newOnDay')}
              </Button>
            )}
          </section>
        </div>
      </div>
      {creating && <EventFormDialog day={creating.day} onClose={() => setCreating(null)} onSaved={(e) => open(e.id)} />}
      {opened && <EventDetailsDialog key={opened.id} event={opened} onClose={() => open(null)} />}
    </div>
  )
}

function EventChip({ event, onOpen }: { event: EventView; onOpen: () => void }) {
  const { i18n } = useTranslation()
  const selfId = useRealtime((s) => s.selfId)
  const own = ownRSVP(event, selfId)
  const time = new Intl.DateTimeFormat(i18n.language, { hour: '2-digit', minute: '2-digit' }).format(new Date(event.starts_at))
  return (
    <button
      type="button"
      onClick={onOpen}
      title={`${time} ${event.title}`}
      className={`truncate rounded px-1 py-px text-left text-[11px] leading-4 ${own === 'going' ? 'bg-accent/25 text-text' : own === 'maybe' ? 'bg-warning/20 text-text' : 'bg-surface-3 text-muted'} hover:brightness-125`}
    >
      <span className="tabular-nums max-sm:hidden">{time} </span>
      {event.title}
    </button>
  )
}

/** One event in a list: time, title, place and the own answer. */
export function EventCard({ event, onOpen }: { event: EventView; onOpen: () => void }) {
  const { t } = useTranslation()
  const selfId = useRealtime((s) => s.selfId)
  const own = ownRSVP(event, selfId)
  const going = event.rsvps.filter((r) => r.status === 'going').length
  return (
    <button
      type="button"
      onClick={onOpen}
      className="flex w-full flex-col gap-0.5 rounded-lg border border-border bg-surface-2 px-3 py-2 text-left hover:border-faint"
    >
      <span className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{event.title}</span>
        {own && (
          <span className={`shrink-0 text-[11px] font-medium ${own === 'going' ? 'text-success' : own === 'maybe' ? 'text-warning' : 'text-faint'}`}>
            {t(`events.rsvp.${own}`)}
          </span>
        )}
      </span>
      <span className="truncate text-xs text-muted">
        <EventTime event={event} short />
      </span>
      <span className="flex items-center gap-3 text-xs text-faint">
        {event.location && (
          <span className="flex min-w-0 items-center gap-1 truncate">
            <Icon name="mapPin" size={12} className="shrink-0" />
            <span className="truncate">{event.location}</span>
          </span>
        )}
        <span className="flex shrink-0 items-center gap-1">
          <Icon name="users" size={12} />
          {t('events.goingCount', { count: going })}
        </span>
      </span>
    </button>
  )
}
