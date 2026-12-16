// Media device lists for the settings, refreshed when devices change.

import { useCallback, useEffect, useState } from 'react'
import { listDevices, mediaErrorKey, onDeviceChange, type DeviceLists } from '../../audio/devices'
import { toast } from '../../stores/toasts'

const EMPTY: DeviceLists = { inputs: [], outputs: [], cameras: [], labelled: false }

export function useDevices() {
  const [devices, setDevices] = useState<DeviceLists>(EMPTY)

  const refresh = useCallback(() => {
    listDevices()
      .then(setDevices)
      .catch(() => setDevices(EMPTY))
  }, [])

  useEffect(() => {
    let cancelled = false
    listDevices()
      .then((d) => {
        if (!cancelled) setDevices(d)
      })
      .catch(() => undefined)
    const off = onDeviceChange(refresh)
    return () => {
      cancelled = true
      off()
    }
  }, [refresh])

  /**
   * Browsers hide device names until the page was granted access once:
   * open (and immediately close) the requested device kind.
   */
  const requestLabels = useCallback(
    async (kind: 'audio' | 'video') => {
      try {
        const stream = await navigator.mediaDevices.getUserMedia(kind === 'audio' ? { audio: true } : { video: true })
        stream.getTracks().forEach((t) => t.stop())
      } catch (err) {
        toast(mediaErrorKey(err), 'error')
      }
      refresh()
    },
    [refresh],
  )

  return { devices, refresh, requestLabels }
}
