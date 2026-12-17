// The social links of a profile: platforms with profile pages open in a new
// tab, the others (BattleTag, friend codes, …) are copied to the clipboard.

import { useTranslation } from 'react-i18next'
import type { SocialLinks } from '../../api/types'
import { Icon } from '../../components/icons'
import { toast } from '../../stores/toasts'
import { profileLinks } from './social'

export function SocialLinksList({ links }: { links: SocialLinks | undefined }) {
  const { t } = useTranslation()
  const items = profileLinks(links)
  if (items.length === 0) return null
  const row = 'flex w-full items-center gap-3 rounded-md px-3 py-1.5 text-left text-sm hover:bg-surface-3'
  return (
    <section className="w-full rounded-lg border border-border bg-surface-2 py-1" aria-label={t('social.title')}>
      <ul>
        {items.map(({ platform, value, url }) => {
          const content = (
            <>
              <span className="w-28 shrink-0 truncate text-xs font-semibold text-muted">{platform.name}</span>
              <span className="min-w-0 flex-1 truncate">{value}</span>
              <Icon name={url ? 'external' : 'copy'} size={14} className="shrink-0 text-faint" />
            </>
          )
          return (
            <li key={platform.key}>
              {url ? (
                <a href={url} target="_blank" rel="noopener noreferrer" className={row} title={t('social.open', { platform: platform.name })}>
                  {content}
                </a>
              ) : (
                <button
                  type="button"
                  className={row}
                  title={t('social.copy', { platform: platform.name })}
                  onClick={() => void navigator.clipboard?.writeText(value).then(() => toast('ui.copied', 'success'))}
                >
                  {content}
                </button>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
