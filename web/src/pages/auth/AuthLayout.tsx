import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { LanguageSwitcher } from '../../components/LanguageSwitcher'
import { useFavicon } from '../../app/favicon'
import { ServerIcon } from '../../components/ServerIcon'
import { Logo } from '../../components/ui'
import { changeServer, inAppShell } from '../../native'
import { useAuthConfig } from './useAuthConfig'

interface AuthLayoutProps {
  title: string
  subtitle?: ReactNode
  children: ReactNode
  /** More room for the content (the download page). */
  wide?: boolean
}

export function AuthLayout({ title, subtitle, children, wide = false }: AuthLayoutProps) {
  const { t } = useTranslation()
  const config = useAuthConfig()
  const serverName = config.data?.server_name ?? 'Helium'
  const icon = config.data?.server_icon_url ?? null
  useFavicon(icon)
  return (
    <div className="flex min-h-full flex-col items-center justify-center px-4 py-10">
      <main className={`w-full ${wide ? 'max-w-2xl' : 'max-w-sm'}`}>
        <div className="mb-6 flex flex-col items-center gap-3 text-center">
          <ServerIcon url={icon} size={64} className="drop-shadow-lg drop-shadow-accent/40" />
          <div>
            <p className="text-sm text-muted">{serverName}</p>
            <h1 className="text-2xl font-semibold">{title}</h1>
            {subtitle && <p className="mt-1 text-sm text-muted">{subtitle}</p>}
          </div>
        </div>
        <div className="rounded-xl border border-border bg-surface p-6 shadow-xl shadow-black/20">{children}</div>
        {config.data?.server_description && (
          <p className="mt-4 text-center text-xs text-muted">{config.data.server_description}</p>
        )}
      </main>
      <footer className="mt-8 flex items-center gap-4 text-xs text-faint">
        <LanguageSwitcher />
        {inAppShell && (
          <button type="button" className="hover:text-text hover:underline" onClick={() => void changeServer()}>
            {t('app.changeServer')}
          </button>
        )}
        {!inAppShell && !wide && (
          <Link to="/download" className="hover:text-text hover:underline">
            {t('downloads.link')}
          </Link>
        )}
        <span className="inline-flex items-center gap-1.5">
          <Logo size={14} />
          {t('app.poweredBy')} · v{__HELIUM_VERSION__}
        </span>
      </footer>
    </div>
  )
}
