// Dashboard overview: status checks, live load (users, connections, voice,
// media traffic), resource meters (disk, database pool) and build/system
// details.

import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { getMetrics, getSystemInfo, type Metrics } from '../../api/admin'
import { hasPermission, Permission } from '../../api/permissions'
import { Section } from '../../components/form'
import { Alert, Spinner, Tag } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { formatBytes, formatDateTime, formatDuration } from '../../lib/format'
import { useRealtime } from '../../stores/realtime'
import { AdminPage, SectionGuard } from './AdminLayout'
import { StatusChecks } from './StatusChecks'

const POLL_MS = 10_000

interface Sample {
  metrics: Metrics
  /** Media bit rates since the previous sample (bit/s), null for the first. */
  inBps: number | null
  outBps: number | null
}

let previous: { at: number; bytesIn: number; bytesOut: number } | null = null

/** Fetches metrics and derives traffic rates from consecutive samples. */
async function sampleMetrics(): Promise<Sample> {
  const metrics = await getMetrics()
  const at = performance.now()
  const prev = previous
  previous = { at, bytesIn: metrics.media.bytes_in, bytesOut: metrics.media.bytes_out }
  if (!prev || at <= prev.at || metrics.media.bytes_in < prev.bytesIn || metrics.media.bytes_out < prev.bytesOut) {
    return { metrics, inBps: null, outBps: null }
  }
  const seconds = (at - prev.at) / 1000
  return {
    metrics,
    inBps: ((metrics.media.bytes_in - prev.bytesIn) * 8) / seconds,
    outBps: ((metrics.media.bytes_out - prev.bytesOut) * 8) / seconds,
  }
}

function compact(n: number, locale: string): string {
  return new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 }).format(n)
}

function bitrate(bps: number | null, locale: string): string {
  if (bps === null) return '–'
  const units = ['bit/s', 'kbit/s', 'Mbit/s', 'Gbit/s']
  let v = bps
  let i = 0
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: v < 10 ? 1 : 0 }).format(v)} ${units[i]}`
}

function StatTile({ label, value, detail }: { label: string; value: string; detail?: ReactNode }) {
  return (
    <div className="flex flex-col gap-1 rounded-lg border border-border bg-surface p-4">
      <dt className="text-sm text-muted">{label}</dt>
      <dd className="text-2xl font-semibold">{value}</dd>
      {detail && <dd className="text-xs text-muted">{detail}</dd>}
    </div>
  )
}

/** A ratio against a limit; the fill turns amber and red as it fills up. */
function MeterRow({ label, value, max, text }: { label: string; value: number; max: number; text: string }) {
  const ratio = max > 0 ? Math.min(1, Math.max(0, value / max)) : 0
  const tone = ratio >= 0.9 ? ['bg-danger', 'bg-danger/20'] : ratio >= 0.75 ? ['bg-warning', 'bg-warning/20'] : ['bg-accent', 'bg-accent/20']
  return (
    <div className="grid gap-1.5 sm:grid-cols-[10rem_1fr_auto] sm:items-center sm:gap-4">
      <span className="text-sm">{label}</span>
      <div
        role="meter"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={max}
        aria-valuenow={value}
        aria-valuetext={text}
        className={`h-2 w-full overflow-hidden rounded-full ${tone[1]}`}
      >
        <div className={`h-full rounded-full ${tone[0]}`} style={{ width: `${ratio * 100}%` }} />
      </div>
      <span className="text-sm text-muted tabular-nums sm:text-right">{text}</span>
    </div>
  )
}

function Loading() {
  const { t } = useTranslation()
  return (
    <div className="flex justify-center py-8">
      <Spinner label={t('app.loading')} />
    </div>
  )
}

function LiveMetrics() {
  const { t, i18n } = useTranslation()
  const locale = i18n.language
  const sample = useQuery({ queryKey: ['admin', 'metrics'], queryFn: sampleMetrics, refetchInterval: POLL_MS, refetchIntervalInBackground: false })
  if (sample.isLoading) return <Loading />
  if (sample.isError || !sample.data) return <Alert>{apiErrorText(sample.error)}</Alert>
  const { metrics: m, inBps, outBps } = sample.data
  const disk = m.storage.disk
  const diskUsed = disk.total_bytes !== undefined && disk.free_bytes !== undefined ? disk.total_bytes - disk.free_bytes : null
  return (
    <>
      <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <StatTile label={t('admin.overview.onlineUsers')} value={compact(m.online_users, locale)} detail={t('admin.overview.connections', { count: m.connections })} />
        <StatTile
          label={t('admin.overview.voice')}
          value={compact(m.media.participants, locale)}
          detail={t('admin.overview.rooms', { count: m.media.rooms })}
        />
        <StatTile label={t('admin.overview.video')} value={compact(m.media.video_tracks, locale)} detail={t('admin.overview.videoHint')} />
        <StatTile label={t('admin.overview.uploads')} value={formatBytes(m.storage.files_bytes, locale)} detail={t('admin.overview.uploadsHint')} />
        <StatTile label={t('admin.overview.mediaIn')} value={bitrate(inBps, locale)} detail={t('admin.overview.total', { size: formatBytes(m.media.bytes_in, locale) })} />
        <StatTile label={t('admin.overview.mediaOut')} value={bitrate(outBps, locale)} detail={t('admin.overview.total', { size: formatBytes(m.media.bytes_out, locale) })} />
        <StatTile label={t('admin.overview.uptime')} value={formatDuration(m.uptime_seconds)} />
        <StatTile
          label={t('admin.overview.virusScan')}
          value={m.runtime.virus_scanning ? t('admin.overview.on') : t('admin.overview.off')}
          detail={t('admin.overview.virusScanHint')}
        />
      </dl>
      <Section title={t('admin.overview.resources')} description={t('admin.overview.resourcesHint', { seconds: POLL_MS / 1000 })}>
        <div className="flex flex-col gap-3">
          {diskUsed !== null && disk.total_bytes !== undefined && (
            <MeterRow
              label={t('admin.overview.disk')}
              value={diskUsed}
              max={disk.total_bytes}
              text={t('admin.overview.usedOf', { used: formatBytes(diskUsed, locale), total: formatBytes(disk.total_bytes, locale) })}
            />
          )}
          <MeterRow
            label={t('admin.overview.dbPool')}
            value={m.database.acquired_conns}
            max={m.database.max_conns}
            text={t('admin.overview.connsOf', { used: m.database.acquired_conns, total: m.database.max_conns })}
          />
          <MeterRow
            label={t('admin.overview.memory')}
            value={m.runtime.heap_bytes}
            max={m.runtime.sys_bytes}
            text={t('admin.overview.usedOf', { used: formatBytes(m.runtime.heap_bytes, locale), total: formatBytes(m.runtime.sys_bytes, locale) })}
          />
        </div>
        <dl className="grid grid-cols-2 gap-x-6 gap-y-1 text-sm sm:grid-cols-4">
          <dt className="text-muted">{t('admin.overview.goroutines')}</dt>
          <dd className="tabular-nums">{m.runtime.goroutines}</dd>
          <dt className="text-muted">{t('admin.overview.cpus')}</dt>
          <dd className="tabular-nums">{m.runtime.cpus}</dd>
          <dt className="text-muted">{t('admin.overview.gc')}</dt>
          <dd className="tabular-nums">{t('admin.overview.gcValue', { count: m.runtime.num_gc, ms: (m.runtime.gc_pause_ns / 1e6).toFixed(2) })}</dd>
          <dt className="text-muted">{t('admin.overview.dbAcquires')}</dt>
          <dd className="tabular-nums">{compact(m.database.acquire_count, locale)}</dd>
        </dl>
      </Section>
    </>
  )
}

function SystemDetails() {
  const { t, i18n } = useTranslation()
  const info = useQuery({ queryKey: ['admin', 'system'], queryFn: getSystemInfo, refetchInterval: 60_000 })
  if (info.isLoading) return <Loading />
  if (info.isError || !info.data) return <Alert>{apiErrorText(info.error)}</Alert>
  const s = info.data
  const rows: [string, ReactNode][] = [
    [t('admin.overview.version'), <Tag tone="accent">{s.build.version}</Tag>],
    [t('admin.overview.commit'), <code className="font-mono text-xs">{s.build.commit}</code>],
    [t('admin.overview.buildDate'), s.build.build_date],
    [t('admin.overview.domain'), s.domain],
    [t('admin.overview.startedAt'), formatDateTime(s.started_at, i18n.language)],
    [t('admin.overview.registeredUsers'), String(s.users)],
    [t('admin.overview.goVersion'), s.go_version],
    [t('admin.overview.postgres'), s.postgres],
  ]
  return (
    <Section title={t('admin.overview.system')}>
      <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
        {rows.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="text-muted">{label}</dt>
            <dd className="min-w-0 break-words">{value}</dd>
          </div>
        ))}
      </dl>
    </Section>
  )
}

export function OverviewPage() {
  const { t } = useTranslation()
  const perms = useRealtime((s) => s.permissions)
  return (
    <SectionGuard section="overview">
      <AdminPage title={t('admin.sections.overview')} description={t('admin.overview.description')}>
        {hasPermission(perms, Permission.ManageServer) && (
          <>
            <StatusChecks />
            <LiveMetrics />
          </>
        )}
        <SystemDetails />
      </AdminPage>
    </SectionGuard>
  )
}
