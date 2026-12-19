// WoW Forever: class icons, the main character next to names in voice
// channels and the characters in member profiles.

import { useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { removeWoWCharacter, wowClassIconUrl, type WoWCharacter, type WoWMain } from '../../../api/apps'
import { ConfirmDialog } from '../../../components/Dialog'
import { Icon } from '../../../components/icons'
import { IconButton, Spinner, Tag } from '../../../components/ui'
import { formatDateTime } from '../../../lib/format'
import { useRealtime } from '../../../stores/realtime'
import { useAppAllowed } from '../apps'
import { armoryUrl, classColor, classTextColor, factionTone, WOW_APP, WOW_MANAGE, wowName } from './settings'
import { useVoiceMain, useWoW, useWoWCharacters, useWoWSettings } from './store'

/** The icon of a playable class; a coloured dot until the server has it. */
export function ClassIcon({ classId, size = 16, label }: { classId: number; size?: number; label?: string }) {
  const [failed, setFailed] = useState(false)
  const style = { width: size, height: size, boxShadow: `0 0 0 1px ${classColor(classId)}` }
  if (failed || classId <= 0) {
    return (
      <span
        role={label ? 'img' : undefined}
        aria-label={label}
        aria-hidden={label ? undefined : true}
        className="inline-block shrink-0 rounded-full"
        style={{ ...style, background: classColor(classId) }}
      />
    )
  }
  return (
    <img
      src={wowClassIconUrl(classId)}
      alt={label ?? ''}
      title={label}
      width={size}
      height={size}
      draggable={false}
      onError={() => setFailed(true)}
      className="inline-block shrink-0 rounded-full object-cover"
      style={style}
    />
  )
}

/**
 * "(Name)" with the class icon, shown after a member's name in voice.
 * onDark: the tag sits on a dark overlay (video tiles) in every theme.
 */
export function WoWMainTag({ userId, size = 14, onDark = false }: { userId: string; size?: number; onDark?: boolean }) {
  const main = useVoiceMain(userId)
  if (!main) return null
  return <MainLabel main={main} size={size} onDark={onDark} />
}

function MainLabel({ main, size, onDark }: { main: WoWMain; size: number; onDark: boolean }) {
  const { t, i18n } = useTranslation()
  const className = wowName(main.class.name, i18n.language)
  const title = t('apps.wow.mainTitle', { name: `${main.name} ${main.surname}`, level: main.level, class: className })
  return (
    <span className="inline-flex min-w-0 shrink items-center gap-1" title={title}>
      <ClassIcon classId={main.class.id} size={size} />
      <span className="truncate text-[0.92em]" style={{ color: classTextColor(main.class.id, onDark) }}>
        ({main.name})
      </span>
      <span className="sr-only">{title}</span>
    </span>
  )
}

/** A character with its details (profile and settings). */
export function CharacterCard({ character: c, actions }: { character: WoWCharacter; actions?: ReactNode }) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  const className = wowName(c.class.name, lang)
  const raceName = wowName(c.race.name, lang)
  const faction = wowName(c.faction.name, lang) || c.faction.type
  return (
    <li className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2 p-3 text-left">
      <div className="flex items-start gap-3">
        <span className="relative shrink-0">
          {c.avatar_url ? (
            <img src={c.avatar_url} alt="" className="h-12 w-12 rounded-md object-cover" style={{ boxShadow: `0 0 0 2px ${classColor(c.class.id)}` }} />
          ) : (
            <span className="flex h-12 w-12 items-center justify-center rounded-md bg-surface-3" style={{ boxShadow: `0 0 0 2px ${classColor(c.class.id)}` }}>
              <ClassIcon classId={c.class.id} size={28} />
            </span>
          )}
          {c.avatar_url && (
            <span className="absolute -right-1.5 -bottom-1.5 rounded-full bg-surface-2 p-px">
              <ClassIcon classId={c.class.id} size={18} label={className} />
            </span>
          )}
        </span>
        <div className="min-w-0 flex-1">
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="truncate font-semibold" style={{ color: classTextColor(c.class.id) }}>
              {c.name} {c.surname}
            </span>
            {c.is_main && (
              <Tag tone="warning">
                <Icon name="star" size={10} />
                {t('apps.wow.main')}
              </Tag>
            )}
            <Tag tone={factionTone(c.faction.type)}>{faction}</Tag>
          </p>
          <p className="text-sm text-muted">
            {t('apps.wow.summary', { level: c.level, race: raceName, class: className })}
            {c.guild && <> · {t('apps.wow.guild', { guild: c.guild })}</>}
          </p>
          <p className="text-xs text-faint">
            {[c.region.toUpperCase(), c.ruleset ? wowName(c.ruleset.name, lang) : null].filter(Boolean).join(' · ')}
            {' · '}
            <a
              href={armoryUrl(c.region, c.slug, lang)}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-0.5 text-accent hover:underline"
            >
              {t('apps.wow.armory')}
              <Icon name="external" size={11} />
            </a>
          </p>
        </div>
        {actions && <div className="flex shrink-0 items-center gap-1">{actions}</div>}
      </div>
      {c.professions.length > 0 && (
        <ul className="grid gap-x-4 gap-y-1.5 sm:grid-cols-2" aria-label={t('apps.wow.professions')}>
          {c.professions.map((p) => {
            const name = wowName(p.name, lang)
            const spec = p.specialization ? wowName(p.specialization, lang) : ''
            const pct = p.max > 0 ? Math.min(100, Math.round((p.skill / p.max) * 100)) : 0
            return (
              <li key={`${p.secondary ? 's' : 'p'}${p.id}`} className="text-xs">
                <div className="flex justify-between gap-2">
                  <span className="truncate">
                    {name}
                    {spec && <span className="text-faint"> · {spec}</span>}
                  </span>
                  <span className="text-muted tabular-nums">{p.max > 0 ? `${p.skill}/${p.max}` : p.skill}</span>
                </div>
                <div className="mt-0.5 h-1 overflow-hidden rounded-full bg-surface-3" aria-hidden="true">
                  <div className={`h-full rounded-full ${p.secondary ? 'bg-faint' : 'bg-accent'}`} style={{ width: `${pct}%` }} />
                </div>
              </li>
            )
          })}
        </ul>
      )}
      <p className="text-[11px] text-faint">
        {c.error === 'not_found'
          ? t('apps.wow.notFoundHint')
          : c.error === 'failed'
            ? t('apps.wow.failedHint', { date: formatDateTime(c.fetched_at) })
            : t('apps.wow.updated', { date: formatDateTime(c.fetched_at) })}
      </p>
    </li>
  )
}

/** The characters section of a member's profile. */
export function WoWProfileSection({ userId }: { userId: string }) {
  const { t } = useTranslation()
  const settings = useWoWSettings()
  const hasMain = useWoW((s) => !!s.mains[userId])
  const selfId = useRealtime((s) => s.selfId)
  const canManage = useAppAllowed(WOW_APP, WOW_MANAGE) && userId !== selfId
  const qc = useQueryClient()
  const [removing, setRemoving] = useState<WoWCharacter | null>(null)
  const query = useWoWCharacters(userId, !!settings)
  if (!settings) return null
  if (query.isPending) return hasMain ? <Spinner small label={t('apps.wow.loading')} /> : null
  const list = query.data ?? []
  if (list.length === 0) return null
  return (
    <section className="flex w-full flex-col gap-2" aria-label={t('apps.wow.characters')}>
      <h3 className="text-left text-xs font-semibold tracking-wide text-muted uppercase">{t('apps.wow.characters')}</h3>
      <ul className="flex flex-col gap-2">
        {list.map((c) => (
          <CharacterCard
            key={c.id}
            character={c}
            actions={
              canManage ? (
                <IconButton icon="trash" size="sm" label={t('apps.wow.settings.remove', { name: `${c.name} ${c.surname}` })} onClick={() => setRemoving(c)} />
              ) : undefined
            }
          />
        ))}
      </ul>
      {removing && (
        <ConfirmDialog
          title={t('apps.wow.settings.removeTitle', { name: `${removing.name} ${removing.surname}` })}
          message={t('apps.wow.removeOtherText')}
          confirmLabel={t('apps.wow.settings.removeConfirm')}
          onConfirm={async () => {
            await removeWoWCharacter(removing.id)
            await qc.invalidateQueries({ queryKey: ['wow', 'characters', userId] })
          }}
          onClose={() => setRemoving(null)}
        />
      )}
    </section>
  )
}
