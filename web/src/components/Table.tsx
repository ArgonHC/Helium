// Data tables for the admin dashboard and settings.

import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, Spinner } from './ui'

export interface Column<T> {
  key: string
  header: string
  render: (row: T) => ReactNode
  className?: string
  /** Hide the visible header text (e.g. action columns). */
  srOnlyHeader?: boolean
}

export interface DataTableProps<T> {
  label: string
  rows: T[]
  columns: Column<T>[]
  rowKey: (row: T) => string
  empty?: ReactNode
  loading?: boolean
  /** Extra attributes for a row, e.g. a highlight. */
  rowClassName?: (row: T) => string
}

export function DataTable<T>({ label, rows, columns, rowKey, empty, loading = false, rowClassName }: DataTableProps<T>) {
  const { t } = useTranslation()
  return (
    <div className="overflow-x-auto rounded-lg border border-border">
      <table className="w-full border-collapse text-left text-sm" aria-label={label} aria-busy={loading || undefined}>
        <thead className="bg-surface-2 text-xs tracking-wide text-muted uppercase">
          <tr>
            {columns.map((c) => (
              <th key={c.key} scope="col" className={`px-3 py-2 font-semibold whitespace-nowrap ${c.className ?? ''}`}>
                {c.srOnlyHeader ? <span className="sr-only">{c.header}</span> : c.header}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={rowKey(row)} className={`border-t border-border align-top hover:bg-surface-2/60 ${rowClassName?.(row) ?? ''}`}>
              {columns.map((c) => (
                <td key={c.key} className={`px-3 py-2 ${c.className ?? ''}`}>
                  {c.render(row)}
                </td>
              ))}
            </tr>
          ))}
          {rows.length === 0 && (
            <tr className="border-t border-border">
              <td colSpan={columns.length} className="px-3 py-8 text-center text-muted">
                {loading ? <Spinner small label={t('app.loading')} /> : (empty ?? t('ui.noEntries'))}
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  )
}

/** Offset pagination: "1–50 of 230" with previous/next buttons. */
export function Pager({ offset, limit, total, onChange }: { offset: number; limit: number; total: number; onChange: (offset: number) => void }) {
  const { t } = useTranslation()
  if (total <= limit && offset === 0) return null
  const from = total === 0 ? 0 : offset + 1
  const to = Math.min(total, offset + limit)
  return (
    <nav aria-label={t('ui.pagination')} className="flex items-center justify-end gap-3 text-sm text-muted">
      <span>{t('ui.range', { from, to, total })}</span>
      <Button variant="secondary" className="px-3 py-1" disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - limit))}>
        {t('ui.previous')}
      </Button>
      <Button variant="secondary" className="px-3 py-1" disabled={offset + limit >= total} onClick={() => onChange(offset + limit)}>
        {t('ui.next')}
      </Button>
    </nav>
  )
}
