// Media device enumeration and change tracking.

export interface DeviceInfo {
  deviceId: string
  label: string
  groupId: string
}

export interface DeviceLists {
  inputs: DeviceInfo[]
  outputs: DeviceInfo[]
  cameras: DeviceInfo[]
  /** Labels are only available after a permission grant. */
  labelled: boolean
}

export const DEFAULT_DEVICE = 'default'

export async function listDevices(): Promise<DeviceLists> {
  if (!navigator.mediaDevices?.enumerateDevices) {
    return { inputs: [], outputs: [], cameras: [], labelled: false }
  }
  const all = await navigator.mediaDevices.enumerateDevices()
  const map = (kind: MediaDeviceKind) =>
    all
      .filter((d) => d.kind === kind && d.deviceId)
      .map((d) => ({ deviceId: d.deviceId, label: d.label, groupId: d.groupId }))
  return {
    inputs: map('audioinput'),
    outputs: map('audiooutput'),
    cameras: map('videoinput'),
    labelled: all.some((d) => d.label !== ''),
  }
}

/** Calls `fn` whenever devices are plugged in or removed. */
export function onDeviceChange(fn: () => void): () => void {
  const md = navigator.mediaDevices
  if (!md?.addEventListener) return () => undefined
  md.addEventListener('devicechange', fn)
  return () => md.removeEventListener('devicechange', fn)
}

/** Whether the browser can route audio output to a chosen device. */
export function outputSelectionSupported(): boolean {
  return (
    typeof AudioContext !== 'undefined' &&
    ('setSinkId' in AudioContext.prototype || 'setSinkId' in HTMLMediaElement.prototype)
  )
}

/** A constraint selecting a device unless the system default is wanted. */
export function deviceConstraint(deviceId: string | undefined): ConstrainDOMString | undefined {
  if (!deviceId || deviceId === DEFAULT_DEVICE) return undefined
  return { exact: deviceId }
}

/** Error names of getUserMedia mapped to translation keys. */
export function mediaErrorKey(err: unknown): string {
  const name = err instanceof DOMException ? err.name : ''
  switch (name) {
    case 'NotAllowedError':
    case 'SecurityError':
      return 'media.error.denied'
    case 'NotFoundError':
    case 'OverconstrainedError':
      return 'media.error.notFound'
    case 'NotReadableError':
    case 'AbortError':
      return 'media.error.busy'
    default:
      return 'media.error.generic'
  }
}
