// Connects the global keyboard shortcuts (shortcuts.ts) to navigation, the
// voice controls and the dialogs. Shortcuts are ignored while another dialog
// is open; the quick switcher and the overview close again on their own key.

import { useEffect, useRef } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { channelTree, useRealtime, type ChannelNode, type RealtimeData } from '../stores/realtime'
import { useUi } from '../stores/ui'
import { useVoice } from '../stores/voice'
import { findNext, isApple, matchShortcut } from './shortcuts'

/** Text and voice channels in sidebar order, as routes. */
export function channelPaths(channels: RealtimeData['channels']): string[] {
  const out: string[] = []
  const walk = (nodes: ChannelNode[]) => {
    for (const n of nodes) {
      if (n.channel.kind !== 'category') out.push(`/channels/${n.channel.id}`)
      walk(n.children)
    }
  }
  walk(channelTree(channels))
  return out
}

/** Direct messages, most recent first, as routes. */
export function dmPaths(dms: RealtimeData['dms']): string[] {
  return Object.values(dms)
    .sort((a, b) => (b.last_message_at ?? '').localeCompare(a.last_message_at ?? ''))
    .map((d) => `/dms/${d.id}`)
}

/** Whether the conversation behind a route has unread messages (muted ones only count mentions). */
export function pathUnread(rt: Pick<RealtimeData, 'readStates' | 'notifications'>, path: string): boolean {
  const [, kind, id] = path.split('/')
  const key = `${kind === 'dms' ? 'd' : 'c'}:${id}`
  const rs = rt.readStates[key]
  if (!rs) return false
  return rs.mention_count > 0 || (rs.unread_count > 0 && !rt.notifications[key]?.muted)
}

export function useShortcuts(): void {
  const navigate = useNavigate()
  const location = useLocation()
  const path = useRef(location.pathname)
  useEffect(() => {
    path.current = location.pathname
  }, [location.pathname])

  useEffect(() => {
    const apple = isApple()
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.isComposing) return
      const id = matchShortcut(e, apple)
      if (!id) return
      const ui = useUi.getState()
      if ((id === 'switcher' || id === 'shortcuts') && ui.modal?.kind === id) {
        e.preventDefault()
        ui.closeModal()
        return
      }
      if (document.getElementById('root')?.inert) return
      e.preventDefault()
      if (e.repeat && (id === 'toggleMute' || id === 'toggleDeaf')) return
      const rt = useRealtime.getState()
      const current = path.current
      switch (id) {
        case 'switcher':
        case 'shortcuts':
          ui.openModal({ kind: id })
          return
        case 'toggleMute':
          useVoice.getState().toggleMute()
          return
        case 'toggleDeaf':
          useVoice.getState().toggleDeaf()
          return
        case 'prevChannel':
        case 'nextChannel': {
          const next = findNext(channelPaths(rt.channels), current, id === 'nextChannel' ? 1 : -1)
          if (next) navigate(next)
          return
        }
        case 'prevUnread':
        case 'nextUnread': {
          const order = [...channelPaths(rt.channels), ...dmPaths(rt.dms)]
          const next = findNext(order, current, id === 'nextUnread' ? 1 : -1, (p) => pathUnread(rt, p))
          if (next) navigate(next)
          return
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [navigate])
}
