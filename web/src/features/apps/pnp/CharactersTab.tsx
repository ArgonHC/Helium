// The characters of the server in the table panel: the own ones (with the
// active character for "/roll stealth"), then everybody else's.

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { PnpCharacter, PnpTable } from '../../../api/apps'
import type { Conversation } from '../../../api/chat'
import { Icon } from '../../../components/icons'
import { Button, Spinner } from '../../../components/ui'
import { displayName, useRealtime } from '../../../stores/realtime'
import { useAppAllowed } from '../apps'
import { CharacterSheet } from './CharacterSheet'
import { Token } from './parts'
import { PNP_APP, PNP_GM } from './rules'
import { activeCharacterOf, setActiveCharacter, sortCharacters, usePnp, usePnpSettings } from './store'

type Open = { id: string } | { id: null }

export function CharactersTab({ conversation, table }: { conversation: Conversation; table: PnpTable | undefined }) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const selfId = useRealtime((s) => s.selfId)
  const characters = usePnp((s) => s.characters)
  const loaded = usePnp((s) => s.charactersLoaded)
  const activeId = usePnp((s) => s.activeCharacter)
  const settings = usePnpSettings()
  const [open, setOpen] = useState<Open | null>(null)

  if (!loaded) {
    return (
      <div className="flex justify-center p-6">
        <Spinner label={t('app.loading')} />
      </div>
    )
  }

  const all = sortCharacters(Object.values(characters))
  const mine = all.filter((c) => c.owner_id === selfId)
  const others = all.filter((c) => c.owner_id !== selfId)
  const active = activeCharacterOf({ characters, activeCharacter: activeId }, selfId)
  const seated = new Set(table?.figures.map((f) => f.character_id).filter(Boolean))
  const max = settings?.max_characters ?? 0
  const openCharacter = open?.id ? characters[open.id] : undefined

  return (
    <div className="flex flex-col gap-4 p-3">
      <section className="flex flex-col gap-2">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-xs font-semibold tracking-wide text-muted uppercase">{t('apps.pnp.characters.mine', { count: mine.length, max })}</h3>
          <Button variant="secondary" className="px-2 py-1 text-xs" disabled={mine.length >= max} onClick={() => setOpen({ id: null })}>
            <Icon name="plus" size={14} />
            {t('apps.pnp.characters.new')}
          </Button>
        </div>
        {mine.length === 0 ? (
          <p className="rounded-lg border border-dashed border-border p-4 text-center text-sm text-muted">{t('apps.pnp.characters.none')}</p>
        ) : (
          <ul className="flex flex-col gap-1.5">
            {mine.map((c) => (
              <CharacterRow
                key={c.id}
                character={c}
                seated={seated.has(c.id)}
                active={active?.id === c.id}
                onActivate={mine.length > 1 ? () => setActiveCharacter(c.id) : undefined}
                onOpen={() => setOpen({ id: c.id })}
              />
            ))}
          </ul>
        )}
        {mine.length > 1 && !active && <p className="text-xs text-warning">{t('apps.pnp.characters.pickActive')}</p>}
        {mine.length > 0 && <p className="text-xs text-faint">{t('apps.pnp.characters.activeHint')}</p>}
      </section>

      {others.length > 0 && (
        <section className="flex flex-col gap-2">
          <h3 className="text-xs font-semibold tracking-wide text-muted uppercase">{t('apps.pnp.characters.others')}</h3>
          <ul className="flex flex-col gap-1.5">
            {others.map((c) => (
              <CharacterRow key={c.id} character={c} seated={seated.has(c.id)} showOwner onOpen={() => setOpen({ id: c.id })} />
            ))}
          </ul>
          {!gm && <p className="text-xs text-faint">{t('apps.pnp.characters.othersHint')}</p>}
        </section>
      )}

      {open && (open.id === null || openCharacter) && (
        <CharacterSheet
          key={open.id ?? 'new'}
          conversation={conversation}
          character={openCharacter ?? null}
          onCreated={(c) => setOpen({ id: c.id })}
          onClose={() => setOpen(null)}
        />
      )}
    </div>
  )
}

function CharacterRow({
  character: c,
  seated,
  active = false,
  showOwner = false,
  onActivate,
  onOpen,
}: {
  character: PnpCharacter
  seated: boolean
  active?: boolean
  showOwner?: boolean
  onActivate?: () => void
  onOpen: () => void
}) {
  const { t } = useTranslation()
  const owner = useRealtime((s) => s.users[c.owner_id])
  const s = c.sheet
  const summary = [s.species, s.class && t('apps.pnp.characters.classLevel', { class: s.class, level: s.level })].filter(Boolean).join(' · ')
  return (
    <li className={`flex items-center gap-2 rounded-lg border p-2 ${active ? 'border-accent bg-accent/10' : 'border-border bg-surface'}`}>
      <button type="button" onClick={onOpen} className="flex min-w-0 flex-1 items-center gap-2 text-left">
        <Token name={c.name} color={s.color} size={32} down={s.hp <= 0} />
        <span className="flex min-w-0 flex-col">
          <span className="flex items-center gap-1.5">
            <span className="truncate text-sm font-medium">{c.name}</span>
            {seated && <span className="shrink-0 rounded bg-surface-3 px-1 text-[10px] text-muted">{t('apps.pnp.characters.seated')}</span>}
          </span>
          <span className="truncate text-xs text-muted">
            {[showOwner ? displayName(owner) : null, summary || t('apps.pnp.characters.levelOnly', { level: s.level })].filter(Boolean).join(' · ')}
          </span>
        </span>
      </button>
      <span className="flex shrink-0 items-center gap-1 text-xs tabular-nums text-muted" title={t('apps.pnp.sheet.hp')}>
        <Icon name="heart" size={12} className={s.hp <= 0 ? 'text-danger' : ''} />
        {s.hp}/{s.hp_max}
      </span>
      {onActivate &&
        (active ? (
          <span className="shrink-0 rounded bg-accent px-1.5 py-0.5 text-[10px] font-semibold text-white">{t('apps.pnp.characters.active')}</span>
        ) : (
          <Button variant="ghost" className="shrink-0 px-1.5 py-0.5 text-[11px]" onClick={onActivate}>
            {t('apps.pnp.characters.makeActive')}
          </Button>
        ))}
    </li>
  )
}
