// Microphone level meter with the voice activation threshold. The level is
// written straight to the DOM (about 30 updates per second) to avoid
// re-rendering React components.

import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { audioEngine, type LevelEvent } from '../audio/engine'

const MIN_DB = -90
const MAX_DB = 0

function percent(db: number): number {
  return Math.min(100, Math.max(0, ((db - MIN_DB) / (MAX_DB - MIN_DB)) * 100))
}

export interface LevelMeterProps {
  /** Voice activation threshold in dBFS; omitted in push-to-talk mode. */
  thresholdDb?: number
  /** Called with the threshold when the user clicks into the meter. */
  onThresholdChange?: (db: number) => void
}

export function LevelMeter({ thresholdDb, onThresholdChange }: LevelMeterProps) {
  const { t } = useTranslation()
  const barRef = useRef<HTMLDivElement>(null)
  const meterRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    let peak = MIN_DB
    let last = 0
    return audioEngine.events.on('level', (ev: LevelEvent) => {
      // Fast attack, slow release for a readable display.
      peak = ev.db > peak ? ev.db : peak - Math.max(0.8, (peak - ev.db) * 0.15)
      const now = performance.now()
      if (now - last < 30) return
      last = now
      const bar = barRef.current
      if (bar) {
        bar.style.width = `${percent(peak)}%`
        bar.dataset.open = ev.open ? 'true' : 'false'
      }
      meterRef.current?.setAttribute('aria-valuenow', String(Math.round(Math.max(MIN_DB, peak))))
    })
  }, [])

  return (
    <div
      ref={meterRef}
      role="meter"
      aria-label={t('settings.audio.level')}
      aria-valuemin={MIN_DB}
      aria-valuemax={MAX_DB}
      aria-valuenow={MIN_DB}
      onClick={(e) => {
        if (!onThresholdChange) return
        const rect = e.currentTarget.getBoundingClientRect()
        const ratio = (e.clientX - rect.left) / rect.width
        onThresholdChange(Math.round(MIN_DB + ratio * (MAX_DB - MIN_DB)))
      }}
      className={`relative h-3 w-full overflow-hidden rounded-full bg-surface-3 ${onThresholdChange ? 'cursor-pointer' : ''}`}
    >
      <div
        ref={barRef}
        data-open="false"
        className="h-full w-0 rounded-full bg-faint transition-[width] duration-75 data-[open=true]:bg-success"
      />
      {thresholdDb !== undefined && (
        <div aria-hidden="true" className="absolute inset-y-0 w-0.5 bg-warning" style={{ left: `${percent(thresholdDb)}%` }} />
      )}
    </div>
  )
}
