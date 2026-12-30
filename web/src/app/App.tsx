import { QueryClient, QueryClientProvider, useQueryClient } from '@tanstack/react-query'
import { lazy, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { getAuthConfig } from '../api/auth'
import { BrowserRouter, Navigate, Outlet, Route, Routes, useLocation } from 'react-router'
import { Toasts } from '../components/Toasts'
import { Spinner } from '../components/ui'
import { setLocale } from '../i18n'
import { AdminIndex, AdminLayout } from '../pages/admin/AdminLayout'
import { movedTarget } from '../features/domain/moved'
import { EventsView } from '../features/events/EventsView'
import { pendingFederationResume } from '../features/federation/resume'
import { HomeView } from '../features/home/HomeView'
import { AppShell, ChannelRoute, DmRoute } from '../pages/app/AppShell'
import { DownloadPage } from '../pages/auth/DownloadPage'
import { FederationAuthorizePage } from '../pages/auth/FederationAuthorizePage'
import { LoginPage } from '../pages/auth/LoginPage'
import { RegisterPage } from '../pages/auth/RegisterPage'
import { SetupMfaPage } from '../pages/auth/SetupMfaPage'
import { UpdatePrompt } from '../pwa/UpdatePrompt'
import { useSession } from '../stores/session'
import { audioEngine } from '../audio/engine'
import './connection'
import './theme'

// The admin dashboard is only loaded by those who open it.
const AppsPage = lazy(() => import('../pages/admin/AppsPage').then((m) => ({ default: m.AppsPage })))
const AppDetailPage = lazy(() => import('../pages/admin/AppsPage').then((m) => ({ default: m.AppDetailPage })))
const AuditPage = lazy(() => import('../pages/admin/AuditPage').then((m) => ({ default: m.AuditPage })))
const BackupsPage = lazy(() => import('../pages/admin/BackupsPage').then((m) => ({ default: m.BackupsPage })))
const ChannelsPage = lazy(() => import('../pages/admin/ChannelsPage').then((m) => ({ default: m.ChannelsPage })))
const BansPage = lazy(() => import('../pages/admin/BansPage').then((m) => ({ default: m.BansPage })))
const EmojisPage = lazy(() => import('../pages/admin/EmojisPage').then((m) => ({ default: m.EmojisPage })))
const BrandingPage = lazy(() => import('../pages/admin/BrandingPage').then((m) => ({ default: m.BrandingPage })))
const FederationPage = lazy(() => import('../pages/admin/FederationPage').then((m) => ({ default: m.FederationPage })))
const DomainPage = lazy(() => import('../pages/admin/DomainPage').then((m) => ({ default: m.DomainPage })))
const IntegrationsPage = lazy(() => import('../pages/admin/IntegrationsPage').then((m) => ({ default: m.IntegrationsPage })))
const InvitesPage = lazy(() => import('../pages/admin/InvitesPage').then((m) => ({ default: m.InvitesPage })))
const RecordingsPage = lazy(() => import('../pages/admin/RecordingsPage').then((m) => ({ default: m.RecordingsPage })))
const OverviewPage = lazy(() => import('../pages/admin/OverviewPage').then((m) => ({ default: m.OverviewPage })))
const RolesPage = lazy(() => import('../pages/admin/RolesPage').then((m) => ({ default: m.RolesPage })))
const SettingsPage = lazy(() => import('../pages/admin/SettingsPage').then((m) => ({ default: m.SettingsPage })))
const UpdatesPage = lazy(() => import('../pages/admin/UpdatesPage').then((m) => ({ default: m.UpdatesPage })))
const UsersPage = lazy(() => import('../pages/admin/UsersPage').then((m) => ({ default: m.UsersPage })))

const queryClient = new QueryClient({
  defaultOptions: { queries: { refetchOnWindowFocus: false, retry: 1 } },
})

/** Pages for signed-out users; signed-in users are sent to the app. */
function AnonymousOnly() {
  const status = useSession((s) => s.status)
  const enrollment = useSession((s) => s.mfaEnrollmentRequired)
  if (status === 'authenticated') return <Navigate to={enrollment ? '/setup-2fa' : '/'} replace />
  return <Outlet />
}

/** The app itself; requires a session with a completed second factor. */
function RequireSession() {
  const status = useSession((s) => s.status)
  const enrollment = useSession((s) => s.mfaEnrollmentRequired)
  const location = useLocation()
  if (status !== 'authenticated') return <Navigate to="/login" replace state={{ from: location.pathname + location.search }} />
  if (enrollment) return <Navigate to="/setup-2fa" replace />
  // A sign-in for another server was interrupted by this server's own sign-in.
  const resume = pendingFederationResume()
  if (resume) return <Navigate to={resume} replace />
  return <Outlet />
}

function RequireEnrollment() {
  const status = useSession((s) => s.status)
  const enrollment = useSession((s) => s.mfaEnrollmentRequired)
  if (status !== 'authenticated') return <Navigate to="/login" replace />
  if (!enrollment) return <Navigate to="/" replace />
  return <Outlet />
}

// Where the page was opened, before the router normalises the path: an old
// address after a domain change forwards to the same place.
const openedAt = { origin: window.location.origin, pathname: window.location.pathname, search: window.location.search, hash: window.location.hash }

function Root() {
  const { t } = useTranslation()
  const status = useSession((s) => s.status)
  const locale = useSession((s) => s.user?.locale)

  useEffect(() => {
    void useSession.getState().bootstrap()
  }, [])

  // Opened on the domain from before a domain change: continue at the new one.
  const queryClient = useQueryClient()
  useEffect(() => {
    queryClient
      .fetchQuery({ queryKey: ['auth-config'], queryFn: getAuthConfig, staleTime: 5 * 60_000 })
      .then((config) => {
        const target = movedTarget(config.moved_to, openedAt)
        if (target) window.location.replace(target)
      })
      .catch(() => {})
  }, [queryClient])

  // The account's language wins once signed in.
  useEffect(() => {
    if (locale) setLocale(locale, false)
  }, [locale])

  // Browsers start AudioContexts suspended until a user gesture.
  useEffect(() => {
    const resume = () => audioEngine.resume()
    window.addEventListener('pointerdown', resume, { passive: true })
    window.addEventListener('keydown', resume)
    return () => {
      window.removeEventListener('pointerdown', resume)
      window.removeEventListener('keydown', resume)
    }
  }, [])

  if (status === 'loading') {
    return (
      <div className="flex h-full items-center justify-center text-muted">
        <Spinner label={t('app.loading')} />
      </div>
    )
  }
  return (
    <Routes>
      <Route element={<AnonymousOnly />}>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/register" element={<RegisterPage />} />
        <Route path="/invite/:code" element={<RegisterPage />} />
      </Route>
      <Route path="/download" element={<DownloadPage />} />
      <Route path="/federation/authorize" element={<FederationAuthorizePage />} />
      <Route element={<RequireEnrollment />}>
        <Route path="/setup-2fa" element={<SetupMfaPage />} />
      </Route>
      <Route element={<RequireSession />}>
        <Route element={<AppShell />}>
          <Route index element={<HomeView />} />
          <Route path="/events" element={<EventsView />} />
          <Route path="/channels/:id" element={<ChannelRoute />} />
          <Route path="/dms/:id" element={<DmRoute />} />
          <Route path="/admin" element={<AdminLayout />}>
            <Route index element={<AdminIndex />} />
            <Route path="overview" element={<OverviewPage />} />
            <Route path="updates" element={<UpdatesPage />} />
            <Route path="users" element={<UsersPage />} />
            <Route path="roles" element={<RolesPage />} />
            <Route path="channels" element={<ChannelsPage />} />
            <Route path="invites" element={<InvitesPage />} />
            <Route path="emojis" element={<EmojisPage />} />
            <Route path="branding" element={<BrandingPage />} />
            <Route path="apps" element={<AppsPage />} />
            <Route path="apps/:id" element={<AppDetailPage />} />
            <Route path="recordings" element={<RecordingsPage />} />
            <Route path="integrations" element={<IntegrationsPage />} />
            <Route path="federation" element={<FederationPage />} />
            <Route path="domain" element={<DomainPage />} />
            <Route path="settings" element={<SettingsPage />} />
            <Route path="audit" element={<AuditPage />} />
            <Route path="backups" element={<BackupsPage />} />
            <Route path="bans" element={<BansPage />} />
            <Route path="*" element={<AdminIndex />} />
          </Route>
        </Route>
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Root />
        <Toasts />
        <UpdatePrompt />
      </BrowserRouter>
    </QueryClientProvider>
  )
}
