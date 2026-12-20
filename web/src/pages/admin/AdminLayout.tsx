// Admin dashboard frame: section navigation, page header and the guard that
// hides sections the signed-in user cannot open.

import { Suspense, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, NavLink, Outlet } from 'react-router'
import { Icon } from '../../components/icons'
import { MembersToggle } from '../../components/MembersToggle'
import { SidebarToggle } from '../../components/SidebarToggle'
import { Alert, Spinner } from '../../components/ui'
import { allowedSections, canOpenSection, type AdminSection } from '../../features/admin/access'
import { useAppAccess } from '../../features/admin/useAppAccess'
import { useRealtime } from '../../stores/realtime'

export function AdminLayout() {
  const { t } = useTranslation()
  const perms = useRealtime((s) => s.permissions)
  const apps = useAppAccess()
  const sections = allowedSections(perms, apps)
  if (sections.length === 0) {
    return (
      <div className="p-6">
        <Alert>{t('errors.forbidden')}</Alert>
      </div>
    )
  }
  return (
    <div className="flex min-h-0 flex-1 flex-col md:flex-row">
      <nav aria-label={t('admin.navigation')} className="shrink-0 border-b border-border bg-surface md:w-56 md:border-r md:border-b-0">
        <div className="flex h-12 items-center gap-2 px-3">
          <SidebarToggle />
          <Icon name="shield" size={18} className="text-muted" />
          <h1 className="font-semibold">{t('admin.title')}</h1>
          <MembersToggle className="ml-auto" />
        </div>
        <ul className="flex gap-1 overflow-x-auto px-2 pb-2 md:flex-col md:overflow-visible">
          {sections.map((s) => (
            <li key={s.id}>
              <NavLink
                to={`/admin/${s.id}`}
                className={({ isActive }) =>
                  `flex items-center gap-2 rounded-md px-3 py-1.5 text-sm whitespace-nowrap ${isActive ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`
                }
              >
                <Icon name={s.icon} size={16} />
                {t(`admin.sections.${s.id}`)}
              </NavLink>
            </li>
          ))}
        </ul>
      </nav>
      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">
        <Suspense
          fallback={
            <div className="flex h-full items-center justify-center text-muted">
              <Spinner label={t('app.loading')} />
            </div>
          }
        >
          <Outlet />
        </Suspense>
      </div>
    </div>
  )
}

/** Sends /admin to the first section the user may open. */
export function AdminIndex() {
  const perms = useRealtime((s) => s.permissions)
  const apps = useAppAccess()
  const first = allowedSections(perms, apps)[0]
  return <Navigate to={first ? `/admin/${first.id}` : '/'} replace />
}

/** Renders a section only with the permission for it. */
export function SectionGuard({ section, children }: { section: AdminSection; children: ReactNode }) {
  const { t } = useTranslation()
  const perms = useRealtime((s) => s.permissions)
  const apps = useAppAccess()
  if (!canOpenSection(perms, section, apps)) {
    return (
      <div className="p-6">
        <Alert>{t('errors.forbidden')}</Alert>
      </div>
    )
  }
  return <>{children}</>
}

/** Page frame with a title, description and header actions. */
export function AdminPage({ title, description, actions, children }: { title: string; description?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="mx-auto flex w-full max-w-6xl flex-col gap-4 p-4 sm:p-6">
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="text-xl font-semibold">{title}</h2>
          {description && <p className="mt-1 text-sm text-muted">{description}</p>}
        </div>
        {actions && <div className="flex flex-wrap gap-2">{actions}</div>}
      </header>
      {children}
    </div>
  )
}
