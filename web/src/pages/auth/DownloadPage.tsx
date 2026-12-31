import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { AppDownloads } from '../../features/downloads/AppDownloads'
import { AuthLayout } from './AuthLayout'

/** Public page with the installers; also reachable while signed in. */
export function DownloadPage() {
  const { t } = useTranslation()
  return (
    <AuthLayout title={t('downloads.title')} subtitle={t('downloads.subtitle', { server: window.location.host })} wide>
      <AppDownloads />
      <p className="mt-5 text-center text-sm">
        <Link to="/" className="text-accent hover:underline">
          {t('downloads.back')}
        </Link>
      </p>
    </AuthLayout>
  )
}
