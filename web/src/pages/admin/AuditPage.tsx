// Audit log viewer with filters, cursor pagination and hash-chain check.

import { useInfiniteQuery, useMutation } from '@tanstack/react-query'
import { Fragment, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { queryAudit, verifyAudit, type AuditEntry, type AuditQuery } from '../../api/admin'
import { SelectField } from '../../components/form'
import { Icon } from '../../components/icons'
import { Alert, Button, IconButton, Spinner, Tag, TextField } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { describeUserAgent, formatDateTime, fromDateTimeLocal } from '../../lib/format'
import { displayName, memberList, useRealtime } from '../../stores/realtime'
import { AdminPage, SectionGuard } from './AdminLayout'

const PAGE = 100

interface Filters {
  q: string
  action: string
  outcome: string
  actor: string
  ip: string
  from: string
  to: string
}

const EMPTY: Filters = { q: '', action: '', outcome: '', actor: '', ip: '', from: '', to: '' }

function toQuery(f: Filters): AuditQuery {
  return {
    q: f.q.trim() || undefined,
    action: f.action.trim() || undefined,
    outcome: f.outcome || undefined,
    actor_id: f.actor || undefined,
    ip: f.ip.trim() || undefined,
    from: fromDateTimeLocal(f.from) ?? undefined,
    to: fromDateTimeLocal(f.to) ?? undefined,
    limit: PAGE,
  }
}

function OutcomeTag({ outcome }: { outcome: AuditEntry['outcome'] }) {
  const { t } = useTranslation()
  const tone = outcome === 'success' ? 'success' : outcome === 'denied' ? 'warning' : 'danger'
  return <Tag tone={tone}>{t(`admin.audit.outcomes.${outcome}`)}</Tag>
}

function EntryRow({ entry }: { entry: AuditEntry }) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const hasDetails = !!entry.metadata && Object.keys(entry.metadata).length > 0
  return (
    <Fragment>
      <tr className="border-t border-border align-top hover:bg-surface-2/60">
        <td className="px-3 py-2 whitespace-nowrap">{formatDateTime(entry.occurred_at, i18n.language)}</td>
        <td className="px-3 py-2">{entry.actor_username ?? <span className="text-muted">{t('admin.audit.system')}</span>}</td>
        <td className="px-3 py-2 font-mono text-xs">{entry.action}</td>
        <td className="px-3 py-2">
          <OutcomeTag outcome={entry.outcome} />
        </td>
        <td className="px-3 py-2 text-xs">
          {entry.target_type ? (
            <span className="flex flex-col">
              <span>{entry.target_type}</span>
              {entry.target_id && <span className="font-mono text-muted">{entry.target_id}</span>}
            </span>
          ) : (
            '–'
          )}
        </td>
        <td className="px-3 py-2 text-xs">
          <span className="flex flex-col">
            <span className="font-mono">{entry.actor_ip ?? '–'}</span>
            {entry.user_agent && <span className="text-muted">{describeUserAgent(entry.user_agent)}</span>}
          </span>
        </td>
        <td className="px-3 py-2 text-right">
          {hasDetails && (
            <IconButton
              icon={open ? 'chevronDown' : 'chevronRight'}
              size="sm"
              label={t('admin.audit.details', { id: entry.id })}
              pressed={open}
              aria-expanded={open}
              onClick={() => setOpen((v) => !v)}
            />
          )}
        </td>
      </tr>
      {open && hasDetails && (
        <tr className="bg-surface-2/50">
          <td colSpan={7} className="px-3 py-2">
            <pre className="max-h-80 overflow-auto rounded bg-surface-3 p-3 font-mono text-xs whitespace-pre-wrap">{JSON.stringify(entry.metadata, null, 2)}</pre>
          </td>
        </tr>
      )}
    </Fragment>
  )
}

export function AuditPage() {
  const { t } = useTranslation()
  const users = useRealtime((s) => s.users)
  const [draft, setDraft] = useState<Filters>(EMPTY)
  const [filters, setFilters] = useState<Filters>(EMPTY)
  const entries = useInfiniteQuery({
    queryKey: ['admin', 'audit', filters],
    initialPageParam: undefined as number | undefined,
    queryFn: ({ pageParam, signal }) => queryAudit({ ...toQuery(filters), before: pageParam }, signal),
    getNextPageParam: (last) => last.next_before ?? undefined,
  })
  const verify = useMutation({ mutationFn: verifyAudit })
  const rows = entries.data?.pages.flatMap((p) => p.entries) ?? []
  const userOptions = memberList(users)
    .sort((a, b) => displayName(a).localeCompare(displayName(b)))
    .map((u) => ({ value: u.id, label: `${displayName(u)} (@${u.username})` }))

  const set = (patch: Partial<Filters>) => setDraft((d) => ({ ...d, ...patch }))
  const apply = (e: FormEvent) => {
    e.preventDefault()
    setFilters(draft)
  }

  return (
    <SectionGuard section="audit">
      <AdminPage
        title={t('admin.sections.audit')}
        description={t('admin.audit.description')}
        actions={
          <Button variant="secondary" busy={verify.isPending} onClick={() => verify.mutate()}>
            <Icon name="shieldCheck" size={16} />
            {t('admin.audit.verify')}
          </Button>
        }
      >
        {verify.isError && <Alert>{apiErrorText(verify.error)}</Alert>}
        {verify.data &&
          (verify.data.valid ? (
            <Alert tone="success">{t('admin.audit.valid', { count: verify.data.entries })}</Alert>
          ) : (
            <Alert>{t('admin.audit.broken', { id: verify.data.first_broken_id ?? '?' })}</Alert>
          ))}
        <form onSubmit={apply} role="search" aria-label={t('admin.audit.filters')} className="grid gap-3 rounded-lg border border-border bg-surface p-4 sm:grid-cols-2 lg:grid-cols-4">
          <TextField label={t('admin.audit.search')} type="search" value={draft.q} maxLength={200} onChange={(e) => set({ q: e.target.value })} />
          <TextField label={t('admin.audit.action')} value={draft.action} maxLength={100} placeholder="auth.login" onChange={(e) => set({ action: e.target.value })} />
          <SelectField
            label={t('admin.audit.outcome')}
            value={draft.outcome}
            onChange={(e) => set({ outcome: e.target.value })}
            options={[
              { value: '', label: t('admin.audit.anyOutcome') },
              { value: 'success', label: t('admin.audit.outcomes.success') },
              { value: 'failure', label: t('admin.audit.outcomes.failure') },
              { value: 'denied', label: t('admin.audit.outcomes.denied') },
            ]}
          />
          <SelectField label={t('admin.audit.actor')} value={draft.actor} onChange={(e) => set({ actor: e.target.value })} options={[{ value: '', label: t('admin.audit.anyActor') }, ...userOptions]} />
          <TextField label={t('admin.audit.ip')} value={draft.ip} placeholder="203.0.113.0/24" onChange={(e) => set({ ip: e.target.value })} />
          <TextField label={t('admin.audit.from')} type="datetime-local" value={draft.from} onChange={(e) => set({ from: e.target.value })} />
          <TextField label={t('admin.audit.to')} type="datetime-local" value={draft.to} onChange={(e) => set({ to: e.target.value })} />
          <div className="flex items-end gap-2">
            <Button type="submit">{t('admin.audit.apply')}</Button>
            <Button
              variant="ghost"
              onClick={() => {
                setDraft(EMPTY)
                setFilters(EMPTY)
              }}
            >
              {t('admin.audit.clear')}
            </Button>
          </div>
        </form>
        {entries.isError && <Alert>{apiErrorText(entries.error)}</Alert>}
        <div className="overflow-x-auto rounded-lg border border-border">
          <table className="w-full border-collapse text-left text-sm" aria-label={t('admin.sections.audit')} aria-busy={entries.isFetching || undefined}>
            <thead className="bg-surface-2 text-xs tracking-wide text-muted uppercase">
              <tr>
                <th scope="col" className="px-3 py-2 font-semibold">
                  {t('admin.audit.time')}
                </th>
                <th scope="col" className="px-3 py-2 font-semibold">
                  {t('admin.audit.actor')}
                </th>
                <th scope="col" className="px-3 py-2 font-semibold">
                  {t('admin.audit.action')}
                </th>
                <th scope="col" className="px-3 py-2 font-semibold">
                  {t('admin.audit.outcome')}
                </th>
                <th scope="col" className="px-3 py-2 font-semibold">
                  {t('admin.audit.target')}
                </th>
                <th scope="col" className="px-3 py-2 font-semibold">
                  {t('admin.audit.origin')}
                </th>
                <th scope="col" className="px-3 py-2">
                  <span className="sr-only">{t('admin.audit.detailsColumn')}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((e) => (
                <EntryRow key={e.id} entry={e} />
              ))}
              {rows.length === 0 && (
                <tr className="border-t border-border">
                  <td colSpan={7} className="px-3 py-8 text-center text-muted">
                    {entries.isLoading ? <Spinner small label={t('app.loading')} /> : t('admin.audit.none')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        {entries.hasNextPage && (
          <div className="flex justify-center">
            <Button variant="secondary" busy={entries.isFetchingNextPage} onClick={() => void entries.fetchNextPage()}>
              {t('admin.audit.more')}
            </Button>
          </div>
        )}
      </AdminPage>
    </SectionGuard>
  )
}
