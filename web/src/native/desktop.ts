// Integration with the desktop apps: clients/desktop (Windows, macOS) and
// clients/linux, which offers the same interface. Loaded only inside the
// app. The app reads global hotkeys for push-to-talk, mute and deafen while
// other programs are focused, shows system notifications and switches
// servers. Hotkeys are only watched while a voice channel or call is active.

import { Channel, invoke } from '@tauri-apps/api/core'
import { isTypingKey, parseBinding, type PttBinding } from '../audio/ptt'
import { useCalls } from '../stores/calls'
import { usePrefs } from '../stores/prefs'
import { companion, useVoice } from '../stores/voice'
import type { AppNotification, HotkeyStatus, NotifyPermission, ShellInfo } from './types'

type NativeBinding = { kind: 'key'; code: string } | { kind: 'mouse'; button: number }

interface Hotkeys {
  ptt: NativeBinding | null
  mute: NativeBinding | null
  deafen: NativeBinding | null
  /** Linux: a voice channel or call is active (see SystemHotkeys). */
  listen?: boolean
}

/**
 * `system`: the system took the key away from all programs (Linux), so the
 * page does not see it even while Helium is focused.
 */
type HotkeyEvent = ({ type: 'ptt'; down: boolean } | { type: 'action'; action: 'mute' | 'deafen' }) & { system?: boolean }

/** The keys are managed by the system (Linux). */
let systemKeys = false

export function shellInfo(): Promise<ShellInfo> {
  return invoke<ShellInfo>('shell_info')
}

export function changeServer(): Promise<void> {
  return invoke('change_server')
}

export function beforeExternalNavigation(): Promise<void> {
  return invoke('allow_external_navigation')
}

export function notificationPermission(): Promise<NotifyPermission> {
  return Promise.resolve('granted')
}

export function notify(n: AppNotification): Promise<void> {
  return invoke('notify', { title: n.title, body: n.body })
}

export function hotkeyStatus(): Promise<HotkeyStatus> {
  return invoke<HotkeyStatus>('hotkey_status')
}

/**
 * macOS: asks for Input Monitoring (System Settings › Privacy & Security).
 * Linux: opens the system's dialog or settings for the keys.
 */
export function requestHotkeyPermission(): Promise<HotkeyStatus> {
  return invoke<HotkeyStatus>('request_hotkey_permission')
}

function toNative(b: PttBinding | null): NativeBinding | null {
  if (!b) return null
  return b.type === 'key' ? { kind: 'key', code: b.code } : { kind: 'mouse', button: b.button }
}

function pushToTalkMode(): boolean {
  const v = useVoice.getState()
  return usePrefs.getState().synced.inputMode === 'ptt' || (!!v.channelId && !!v.join?.force_push_to_talk)
}

function wanted(): Hotkeys {
  const v = useVoice.getState()
  const call = useCalls.getState().call
  const { synced, device } = usePrefs.getState()
  if (!v.channelId && !call) return { ptt: null, mute: null, deafen: null }
  return {
    ptt: pushToTalkMode() ? toNative(parseBinding(synced.pttKey)) : null,
    mute: toNative(parseBinding(device.hotkeyMute)),
    deafen: v.channelId ? toNative(parseBinding(device.hotkeyDeafen)) : null,
    ...(systemKeys ? { listen: true } : {}),
  }
}

let current = ''

function sync(): void {
  const hotkeys = wanted()
  const key = JSON.stringify(hotkeys)
  if (key === current) return
  current = key
  invoke('set_hotkeys', { hotkeys }).catch((err: unknown) => console.warn('setting hotkeys failed', err))
  if (!hotkeys.ptt && !hotkeys.listen) releasePtt()
}

// Push-to-talk while Helium is focused is handled by the page itself (it
// ignores typing keys in text fields); the global key only counts when it
// was pressed while another program had the focus. Keys managed by the
// system never reach the page, so they always count.
let externalPtt = false

function releasePtt(): void {
  if (!externalPtt) return
  externalPtt = false
  companion.events.emit('ptt', false)
}

function typingInHelium(binding: NativeBinding | null): boolean {
  if (!document.hasFocus() || binding?.kind !== 'key' || !isTypingKey(binding.code)) return false
  const el = document.activeElement
  if (!(el instanceof HTMLElement)) return false
  return (
    el.isContentEditable ||
    el.tagName === 'TEXTAREA' ||
    (el.tagName === 'INPUT' && !['checkbox', 'radio', 'button', 'range'].includes((el as HTMLInputElement).type))
  )
}

function onHotkey(ev: HotkeyEvent): void {
  if (ev.type === 'ptt') {
    if (ev.down && (ev.system ? pushToTalkMode() : !document.hasFocus())) {
      externalPtt = true
      companion.events.emit('ptt', true)
    } else if (!ev.down) {
      releasePtt()
    }
    return
  }
  const hotkeys = JSON.parse(current || 'null') as Hotkeys | null
  if (!ev.system && typingInHelium(ev.action === 'mute' ? (hotkeys?.mute ?? null) : (hotkeys?.deafen ?? null))) return
  const v = useVoice.getState()
  if (v.channelId) {
    companion.events.emit('action', ev.action === 'mute' ? 'toggle_mute' : 'toggle_deafen')
  } else if (ev.action === 'mute' && useCalls.getState().call) {
    useCalls.getState().toggleMute()
  }
}

let initialized = false

export function init(): void {
  if (initialized) return
  initialized = true
  document.documentElement.dataset.shell = 'desktop'
  const channel = new Channel<HotkeyEvent>()
  channel.onmessage = onHotkey
  invoke('attach', { events: channel })
    .then(hotkeyStatus)
    .then((status) => {
      systemKeys = !!status.system
      sync()
    })
    .catch((err: unknown) => console.warn('desktop app not reachable', err))
  useVoice.subscribe(sync)
  useCalls.subscribe(sync)
  usePrefs.subscribe(sync)
}
