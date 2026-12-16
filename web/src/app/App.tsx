import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { BrowserRouter, Navigate, Outlet, Route, Routes, useLocation } from 'react-router'
import { Toasts } from '../components/Toasts'
import { Spinner } from '../components/ui'
import { setLocale } from '../i18n'
import { AppShell, ChannelRoute, DmRoute, HomeView } from '../pages/app/AppShell'
import { LoginPage } from '../pages/auth/LoginPage'
import { RegisterPage } from '../pages/auth/RegisterPage'
import { SetupMfaPage } from '../pages/auth/SetupMfaPage'
import { UpdatePrompt } from '../pwa/UpdatePrompt'
import { useSession } from '../stores/session'
import { audioEngine } from '../audio/engine'
import './connection'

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
  if (status !== 'authenticated') return <Navigate to="/login" replace state={{ from: location.pathname }} />
  if (enrollment) return <Navigate to="/setup-2fa" replace />
  return <Outlet />
}

function RequireEnrollment() {
  const status = useSession((s) => s.status)
  const enrollment = useSession((s) => s.mfaEnrollmentRequired)
  if (status !== 'authenticated') return <Navigate to="/login" replace />
  if (!enrollment) return <Navigate to="/" replace />
  return <Outlet />
}

function Root() {
  const { t } = useTranslation()
  const status = useSession((s) => s.status)
  const locale = useSession((s) => s.user?.locale)

  useEffect(() => {
    void useSession.getState().bootstrap()
  }, [])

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
      <Route element={<RequireEnrollment />}>
        <Route path="/setup-2fa" element={<SetupMfaPage />} />
      </Route>
      <Route element={<RequireSession />}>
        <Route element={<AppShell />}>
          <Route index element={<HomeView />} />
          <Route path="/channels/:id" element={<ChannelRoute />} />
          <Route path="/dms/:id" element={<DmRoute />} />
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
