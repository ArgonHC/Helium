// Date and time range of an event in the UI language.

import { useTranslation } from 'react-i18next'
import type { EventView } from '../../api/types'
import { sameDay } from './calendar'

export function EventTime({ event, short = false }: { event: Pick<EventView, 'starts_at' | 'ends_at'>; short?: boolean }) {
  const { i18n } = useTranslation()
  const start = new Date(event.starts_at)
  const end = event.ends_at ? new Date(event.ends_at) : null
  const day: Intl.DateTimeFormatOptions = short
    ? { weekday: 'short', day: 'numeric', month: 'short' }
    : { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }
  const time: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit' }
  const fmt = new Intl.DateTimeFormat(i18n.language, { ...day, ...time })
  let text: string
  if (!end) text = fmt.format(start)
  else if (sameDay(start, end)) text = `${fmt.format(start)}–${new Intl.DateTimeFormat(i18n.language, time).format(end)}`
  else text = `${fmt.format(start)} – ${fmt.format(end)}`
  return <time dateTime={event.starts_at}>{text}</time>
}
