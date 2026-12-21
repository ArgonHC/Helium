// A D&D 5e character sheet: shown with roll buttons (the server rolls and
// posts the result to the channel) and quick changes during play, or as a
// form to create and edit the character.

import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  createPnpCharacter,
  deletePnpCharacter,
  updatePnpCharacter,
  updatePnpVitals,
  type PnpAttack,
  type PnpCharacter,
  type PnpResource,
  type PnpSheet,
  type PnpVitals,
} from '../../../api/apps'
import type { Conversation } from '../../../api/chat'
import { ConfirmDialog, Dialog } from '../../../components/Dialog'
import { Checkbox, SelectField, TextArea } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Alert, Button, IconButton, TextField } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { displayName, useRealtime } from '../../../stores/realtime'
import { useAppAllowed } from '../apps'
import { attempt, rollInto } from './actions'
import { ColorPicker, Token } from './parts'
import {
  ABILITIES,
  CONDITIONS,
  defaultSheet,
  formatBonus,
  initiativeModifier,
  MAX_ATTACKS,
  MAX_NAME,
  MAX_NOTES,
  MAX_RESOURCES,
  MAX_SHORT,
  modifier,
  passivePerception,
  PNP_APP,
  PNP_GM,
  proficiency,
  saveModifier,
  SKILLS,
  skillModifier,
  type Ability,
} from './rules'
import { applyCharacter, usePnpSettings } from './store'

type Mode = '' | 'adv' | 'dis'

export function CharacterSheet({
  conversation,
  character,
  onCreated,
  onClose,
}: {
  conversation: Conversation
  character: PnpCharacter | null
  onCreated: (c: PnpCharacter) => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const selfId = useRealtime((s) => s.selfId)
  const [editing, setEditing] = useState(character === null)
  const [deleting, setDeleting] = useState(false)
  const canEdit = !character || gm || character.owner_id === selfId

  if (editing || !character) {
    return (
      <SheetEditor
        character={character}
        onSaved={(c) => {
          applyCharacter(c)
          if (character) setEditing(false)
          else onCreated(c)
        }}
        onCancel={() => (character ? setEditing(false) : onClose())}
      />
    )
  }

  return (
    <Dialog
      title={character.name}
      size="xl"
      onClose={onClose}
      footer={
        canEdit ? (
          <>
            <Button variant="ghost" className="mr-auto text-danger" onClick={() => setDeleting(true)}>
              <Icon name="trash" size={16} />
              {t('apps.pnp.characters.delete')}
            </Button>
            <Button variant="secondary" onClick={() => setEditing(true)}>
              <Icon name="edit" size={16} />
              {t('apps.pnp.characters.edit')}
            </Button>
          </>
        ) : undefined
      }
    >
      <SheetView conversation={conversation} character={character} canEdit={canEdit} />
      {deleting && (
        <ConfirmDialog
          title={t('apps.pnp.characters.deleteTitle', { name: character.name })}
          message={t('apps.pnp.characters.deleteText')}
          confirmLabel={t('apps.pnp.characters.delete')}
          onConfirm={async () => {
            await deletePnpCharacter(character.id)
            applyCharacter(undefined, character.id)
            onClose()
          }}
          onClose={() => setDeleting(false)}
        />
      )}
    </Dialog>
  )
}

function SheetView({ conversation, character: c, canEdit }: { conversation: Conversation; character: PnpCharacter; canEdit: boolean }) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const settings = usePnpSettings()
  const owner = useRealtime((s) => s.users[c.owner_id])
  const [mode, setMode] = useState<Mode>('')
  const [secret, setSecret] = useState(false)
  const [rolling, setRolling] = useState<string | null>(null)
  const [amount, setAmount] = useState('')
  const s = c.sheet
  const secretAllowed = conversation.kind === 'channel' && (gm || !!settings?.secret_rolls)

  const roll = async (check: string) => {
    // Buttons stay enabled (and focused) while a roll runs; extra clicks wait.
    if (rolling) return
    setRolling(check)
    await rollInto(conversation, { check, character_id: c.id, ...(mode ? { mode } : {}), ...(secret && secretAllowed ? { secret: true } : {}) })
    setRolling(null)
  }
  const vitals = (v: PnpVitals) => attempt(() => updatePnpVitals(c.id, v).then(applyCharacter))
  const hp = (sign: 1 | -1) => {
    const n = parseInt(amount, 10)
    if (!Number.isFinite(n) || n <= 0) return
    void vitals({ hp_delta: sign * n }).then((ok) => ok && setAmount(''))
  }
  const toggleCondition = (k: string) => void vitals({ conditions: s.conditions.includes(k) ? s.conditions.filter((x) => x !== k) : [...s.conditions, k] })
  const rollButton = (check: string, text: string, label: string, className = '') => (
    <RollButton label={label} busy={rolling === check} disabled={!canEdit} onClick={() => void roll(check)} className={className}>
      {text}
    </RollButton>
  )

  const subline = [
    s.species,
    s.class && t('apps.pnp.characters.classLevel', { class: s.class, level: s.level }),
    !s.class && t('apps.pnp.characters.levelOnly', { level: s.level }),
    s.background,
    s.alignment,
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-3">
        <Token name={c.name} color={s.color} size={48} down={s.hp <= 0} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm text-muted">{subline}</p>
          <p className="text-xs text-faint">{t('apps.pnp.characters.owner', { name: displayName(owner) })}</p>
        </div>
        <button
          type="button"
          disabled={!canEdit}
          aria-pressed={s.inspiration}
          onClick={() => void vitals({ inspiration: !s.inspiration })}
          className={`flex shrink-0 items-center gap-1 rounded-full px-2 py-1 text-xs font-medium ${s.inspiration ? 'bg-warning/20 text-warning' : 'bg-surface-3 text-muted'} disabled:cursor-default`}
        >
          <Icon name="star" size={14} />
          {t('apps.pnp.sheet.inspiration')}
        </button>
      </div>

      <div className="grid grid-cols-3 gap-2 sm:grid-cols-6">
        <Stat label={t('apps.pnp.sheet.ac')}>{s.ac}</Stat>
        <Stat label={t('apps.pnp.sheet.hp')}>
          <span className={s.hp <= 0 ? 'text-danger' : ''}>{s.hp}</span>
          <span className="text-sm font-normal text-muted">/{s.hp_max}</span>
          {s.hp_temp > 0 && <span className="text-sm font-normal text-accent"> +{s.hp_temp}</span>}
        </Stat>
        <Stat label={t('apps.pnp.sheet.speed')}>{s.speed || '–'}</Stat>
        <Stat label={t('apps.pnp.sheet.initiative')}>
          {rollButton('initiative', formatBonus(initiativeModifier(s)), t('apps.pnp.sheet.rollInitiative'), 'text-lg')}
        </Stat>
        <Stat label={t('apps.pnp.sheet.proficiency')}>{formatBonus(proficiency(s.level))}</Stat>
        <Stat label={t('apps.pnp.sheet.passive')}>{passivePerception(s)}</Stat>
      </div>

      {canEdit && (
        <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-surface-2 p-2">
          <span className="text-xs font-semibold tracking-wide text-muted uppercase">{t('apps.pnp.sheet.rollMode')}</span>
          <div role="radiogroup" aria-label={t('apps.pnp.sheet.rollMode')} className="flex overflow-hidden rounded-md border border-border">
            {(['', 'adv', 'dis'] as const).map((m) => (
              <button
                key={m || 'normal'}
                type="button"
                role="radio"
                aria-checked={mode === m}
                onClick={() => setMode(m)}
                className={`px-2.5 py-1 text-xs ${mode === m ? 'bg-accent text-white' : 'bg-surface text-muted hover:text-text'}`}
              >
                {t(m === 'adv' ? 'apps.pnp.roll.advantage' : m === 'dis' ? 'apps.pnp.roll.disadvantage' : 'apps.pnp.sheet.normal')}
              </button>
            ))}
          </div>
          {secretAllowed && <Checkbox label={t('apps.pnp.sheet.secret')} checked={secret} onChange={setSecret} />}
          <span className="ml-auto text-xs text-faint">{t('apps.pnp.sheet.rollHint')}</span>
        </div>
      )}

      <div className="grid gap-4 md:grid-cols-2">
        <div className="flex flex-col gap-4">
          <Block title={t('apps.pnp.sheet.abilities')}>
            <div className="grid grid-cols-3 gap-2">
              {ABILITIES.map((a) => (
                <div key={a} className="flex flex-col items-center gap-1 rounded-lg border border-border bg-surface-2 p-2">
                  <span className="text-[11px] font-semibold tracking-wide text-muted uppercase">{t(`apps.pnp.abilities.${a}`)}</span>
                  {rollButton(
                    `ability:${a}`,
                    formatBonus(modifier(s.abilities[a] ?? 10)),
                    t('apps.pnp.roll.kinds.check', { name: t(`apps.pnp.abilities.${a}`) }),
                    'text-xl',
                  )}
                  <span className="text-xs text-muted tabular-nums">{s.abilities[a] ?? 10}</span>
                  <span className="flex items-center gap-1 text-[11px] text-muted">
                    <ProfDot level={s.saves.includes(a) ? 1 : 0} />
                    {t('apps.pnp.sheet.save')}
                    {rollButton(`save:${a}`, formatBonus(saveModifier(s, a)), t('apps.pnp.roll.kinds.save', { name: t(`apps.pnp.abilities.${a}`) }), 'text-xs')}
                  </span>
                </div>
              ))}
            </div>
          </Block>
          <Block title={t('apps.pnp.sheet.skills')}>
            <ul className="flex flex-col">
              {sortedSkills(t).map(([k, a]) => (
                <li key={k} className="flex items-center gap-2 border-b border-border/50 py-0.5 last:border-0">
                  <ProfDot level={s.skills[k] ?? 0} />
                  <span className="min-w-0 flex-1 truncate text-sm">
                    {t(`apps.pnp.skills.${k}`)} <span className="text-xs text-faint">({t(`apps.pnp.abilityShort.${a}`)})</span>
                  </span>
                  {rollButton(`skill:${k}`, formatBonus(skillModifier(s, k)), t(`apps.pnp.skills.${k}`), 'text-sm')}
                </li>
              ))}
            </ul>
          </Block>
        </div>

        <div className="flex flex-col gap-4">
          {canEdit && (
            <Block title={t('apps.pnp.sheet.hp')}>
              <div className="flex flex-wrap items-end gap-1.5">
                <TextField
                  label={t('apps.pnp.figures.amount')}
                  type="number"
                  min={1}
                  max={999}
                  inputMode="numeric"
                  className="w-20"
                  value={amount}
                  onChange={(e) => setAmount(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      hp(-1)
                    }
                  }}
                />
                <Button variant="danger" className="px-2 py-2 text-xs" onClick={() => hp(-1)}>
                  {t('apps.pnp.figures.damage')}
                </Button>
                <Button variant="secondary" className="px-2 py-2 text-xs" onClick={() => hp(1)}>
                  <Icon name="heart" size={14} />
                  {t('apps.pnp.figures.heal')}
                </Button>
                <Button
                  variant="ghost"
                  className="px-2 py-2 text-xs"
                  onClick={() => {
                    const n = parseInt(amount, 10)
                    if (Number.isFinite(n) && n >= 0) void vitals({ hp_temp: n }).then((ok) => ok && setAmount(''))
                  }}
                >
                  {t('apps.pnp.sheet.setTemp')}
                </Button>
              </div>
              {s.hp <= 0 && (
                <div className="mt-2 flex flex-wrap items-center gap-3 rounded-md bg-danger/10 p-2 text-xs">
                  <span className="font-semibold text-danger">{t('apps.pnp.sheet.deathSaves')}</span>
                  <DeathTrack
                    label={t('apps.pnp.sheet.successes')}
                    value={s.death_saves.successes}
                    tone="success"
                    onChange={(n) => void vitals({ death_saves: { ...s.death_saves, successes: n } })}
                  />
                  <DeathTrack
                    label={t('apps.pnp.sheet.failures')}
                    value={s.death_saves.failures}
                    tone="danger"
                    onChange={(n) => void vitals({ death_saves: { ...s.death_saves, failures: n } })}
                  />
                  {rollButton('death', t('apps.pnp.roll.kinds.death'), t('apps.pnp.roll.kinds.death'), 'ml-auto')}
                </div>
              )}
            </Block>
          )}

          <Block title={t('apps.pnp.sheet.conditions')}>
            <div className="flex flex-wrap gap-1">
              {(canEdit ? CONDITIONS : CONDITIONS.filter((k) => s.conditions.includes(k))).map((k) => {
                const on = s.conditions.includes(k)
                return (
                  <button
                    key={k}
                    type="button"
                    disabled={!canEdit}
                    aria-pressed={on}
                    onClick={() => toggleCondition(k)}
                    className={`rounded px-1.5 py-0.5 text-[11px] disabled:cursor-default ${on ? 'bg-warning/20 font-medium text-warning' : 'bg-surface-3 text-muted hover:text-text'}`}
                  >
                    {t(`apps.pnp.conditions.${k}`)}
                  </button>
                )
              })}
              {!canEdit && s.conditions.length === 0 && <span className="text-xs text-faint">{t('ui.none')}</span>}
            </div>
          </Block>

          <Block title={t('apps.pnp.sheet.attacks')}>
            {s.attacks.length === 0 ? (
              <p className="text-xs text-faint">{t('apps.pnp.sheet.noAttacks')}</p>
            ) : (
              <ul className="flex flex-col gap-1">
                {s.attacks.map((a) => (
                  <li key={a.id} className="flex items-center gap-2 rounded-md bg-surface-2 px-2 py-1">
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-medium">{a.name}</span>
                      {a.note && <span className="block truncate text-xs text-muted">{a.note}</span>}
                    </span>
                    {rollButton(`attack:${a.id}`, formatBonus(a.bonus), t('apps.pnp.sheet.rollAttack', { name: a.name }), 'text-sm')}
                    <span className="w-20 shrink-0 text-right font-mono text-xs text-muted">{a.damage || '–'}</span>
                  </li>
                ))}
              </ul>
            )}
            {s.hit_dice && <p className="mt-2 text-xs text-muted">{t('apps.pnp.sheet.hitDiceValue', { dice: s.hit_dice })}</p>}
          </Block>

          {s.resources.length > 0 && (
            <Block title={t('apps.pnp.sheet.resources')}>
              <ul className="flex flex-col gap-1">
                {s.resources.map((r) => (
                  <li key={r.id} className="flex items-center gap-2 text-sm">
                    <span className="min-w-0 flex-1 truncate">{r.name}</span>
                    {canEdit && (
                      <IconButton
                        icon="minus"
                        size="sm"
                        label={t('apps.pnp.sheet.useResource', { name: r.name })}
                        disabled={r.current <= 0}
                        onClick={() => void vitals({ resources: { [r.id]: r.current - 1 } })}
                      />
                    )}
                    <span className="w-14 text-center tabular-nums">
                      {r.current}/{r.max}
                    </span>
                    {canEdit && (
                      <IconButton
                        icon="plus"
                        size="sm"
                        label={t('apps.pnp.sheet.restoreResource', { name: r.name })}
                        disabled={r.current >= r.max}
                        onClick={() => void vitals({ resources: { [r.id]: r.current + 1 } })}
                      />
                    )}
                  </li>
                ))}
              </ul>
            </Block>
          )}

          {s.notes && (
            <Block title={t('apps.pnp.sheet.notes')}>
              <p className="text-sm break-words whitespace-pre-wrap">{s.notes}</p>
            </Block>
          )}
        </div>
      </div>
    </div>
  )
}

/** Skills in the alphabetical order of the current language. */
function sortedSkills(t: (key: string) => string): [string, Ability][] {
  return Object.entries(SKILLS).sort(([a], [b]) => t(`apps.pnp.skills.${a}`).localeCompare(t(`apps.pnp.skills.${b}`)))
}

function Block({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-xs font-semibold tracking-wide text-muted uppercase">{title}</h3>
      {children}
    </section>
  )
}

function Stat({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-0.5 rounded-lg border border-border bg-surface-2 px-2 py-1.5 text-center">
      <span className="text-[10px] font-semibold tracking-wide text-muted uppercase">{label}</span>
      <span className="text-lg font-bold tabular-nums">{children}</span>
    </div>
  )
}

/** Proficiency marker: empty, proficient, expertise. */
function ProfDot({ level }: { level: number }) {
  return (
    <span
      aria-hidden="true"
      className={`inline-block h-2.5 w-2.5 shrink-0 rounded-full border ${level >= 2 ? 'border-accent bg-accent ring-2 ring-accent/30' : level === 1 ? 'border-accent bg-accent' : 'border-border'}`}
    />
  )
}

function RollButton({
  label,
  busy,
  disabled,
  onClick,
  className = '',
  children,
}: {
  label: string
  busy: boolean
  disabled: boolean
  onClick: () => void
  className?: string
  children: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <button
      type="button"
      aria-label={t('apps.pnp.sheet.rollLabel', { name: label })}
      title={t('apps.pnp.sheet.rollLabel', { name: label })}
      disabled={disabled}
      aria-busy={busy || undefined}
      onClick={onClick}
      className={`inline-flex items-center gap-1 rounded-md px-1.5 font-bold tabular-nums transition-colors enabled:text-accent enabled:hover:bg-accent/15 disabled:cursor-default ${busy ? 'animate-pulse' : ''} ${className}`}
    >
      {children}
    </button>
  )
}

function DeathTrack({ label, value, tone, onChange }: { label: string; value: number; tone: 'success' | 'danger'; onChange: (n: number) => void }) {
  return (
    <span className="flex items-center gap-1" role="group" aria-label={label}>
      <span className="text-muted">{label}</span>
      {[1, 2, 3].map((n) => (
        <button
          key={n}
          type="button"
          aria-pressed={value >= n}
          aria-label={`${label} ${n}`}
          onClick={() => onChange(value >= n ? n - 1 : n)}
          className={`h-3.5 w-3.5 rounded-full border ${value >= n ? (tone === 'success' ? 'border-success bg-success' : 'border-danger bg-danger') : 'border-border bg-surface'}`}
        />
      ))}
    </span>
  )
}

// Editing ------------------------------------------------------------------

/** An id as the server keeps it (8 hex characters). */
function newId(): string {
  const b = new Uint8Array(4)
  crypto.getRandomValues(b)
  return [...b].map((x) => x.toString(16).padStart(2, '0')).join('')
}

function NumberField({
  label,
  value,
  min,
  max,
  onChange,
  className = '',
}: {
  label: string
  value: number
  min: number
  max: number
  onChange: (n: number) => void
  className?: string
}) {
  const [text, setText] = useState(String(value))
  return (
    <TextField
      label={label}
      type="number"
      inputMode="numeric"
      min={min}
      max={max}
      required
      className={className}
      value={text}
      onChange={(e) => {
        setText(e.target.value)
        const n = parseInt(e.target.value, 10)
        if (Number.isFinite(n)) onChange(n)
      }}
      onBlur={() => setText(String(value))}
    />
  )
}

function SheetEditor({ character, onSaved, onCancel }: { character: PnpCharacter | null; onSaved: (c: PnpCharacter) => void; onCancel: () => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState(character?.name ?? '')
  const [sheet, setSheet] = useState<PnpSheet>(() => structuredClone(character?.sheet ?? defaultSheet()))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const set = <K extends keyof PnpSheet>(k: K, v: PnpSheet[K]) => setSheet((s) => ({ ...s, [k]: v }))
  const setAttack = (i: number, a: Partial<PnpAttack>) =>
    set(
      'attacks',
      sheet.attacks.map((x, j) => (j === i ? { ...x, ...a } : x)),
    )
  const setResource = (i: number, r: Partial<PnpResource>) =>
    set(
      'resources',
      sheet.resources.map((x, j) => (j === i ? { ...x, ...r } : x)),
    )

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      // New resources start full; known ones keep their uses.
      const known = new Set(character?.sheet.resources.map((r) => r.id))
      const resources = sheet.resources.map((r) => ({ ...r, current: known.has(r.id) ? Math.min(r.current, r.max) : r.max }))
      const clean: PnpSheet = { ...sheet, hp: Math.min(sheet.hp, sheet.hp_max), resources }
      const saved = character ? await updatePnpCharacter(character.id, name.trim(), clean) : await createPnpCharacter(name.trim(), clean)
      onSaved(saved)
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }

  return (
    <Dialog
      title={character ? t('apps.pnp.characters.editTitle', { name: character.name }) : t('apps.pnp.characters.newTitle')}
      size="xl"
      onClose={onCancel}
      dismissible={false}
      footer={
        <>
          <Button variant="ghost" onClick={onCancel}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="pnp-sheet" busy={busy} disabled={!name.trim()}>
            {t(character ? 'ui.save' : 'apps.pnp.characters.create')}
          </Button>
        </>
      }
    >
      <form id="pnp-sheet" onSubmit={(e) => void submit(e)} className="flex flex-col gap-5">
        {error && <Alert>{error}</Alert>}
        <Block title={t('apps.pnp.sheet.basics')}>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <TextField
              label={t('apps.pnp.sheet.name')}
              className="col-span-2"
              value={name}
              maxLength={MAX_NAME}
              required
              data-autofocus
              onChange={(e) => setName(e.target.value)}
            />
            <TextField label={t('apps.pnp.sheet.species')} value={sheet.species} maxLength={MAX_SHORT} onChange={(e) => set('species', e.target.value)} />
            <TextField label={t('apps.pnp.sheet.class')} value={sheet.class} maxLength={MAX_SHORT} onChange={(e) => set('class', e.target.value)} />
            <NumberField label={t('apps.pnp.sheet.level')} min={1} max={20} value={sheet.level} onChange={(n) => set('level', n)} />
            <TextField
              label={t('apps.pnp.sheet.background')}
              value={sheet.background}
              maxLength={MAX_SHORT}
              onChange={(e) => set('background', e.target.value)}
            />
            <TextField
              label={t('apps.pnp.sheet.alignment')}
              className="col-span-2"
              value={sheet.alignment}
              maxLength={MAX_SHORT}
              onChange={(e) => set('alignment', e.target.value)}
            />
          </div>
          <ColorPicker label={t('apps.pnp.sheet.color')} value={sheet.color} onChange={(c) => set('color', c)} />
        </Block>

        <Block title={t('apps.pnp.sheet.abilities')}>
          <div className="grid grid-cols-3 gap-3 sm:grid-cols-6">
            {ABILITIES.map((a) => (
              <div key={a} className="flex flex-col gap-1.5 rounded-lg border border-border p-2">
                <NumberField
                  label={t(`apps.pnp.abilities.${a}`)}
                  min={1}
                  max={30}
                  value={sheet.abilities[a] ?? 10}
                  onChange={(n) => set('abilities', { ...sheet.abilities, [a]: n })}
                />
                <span className="text-center text-xs text-muted">{formatBonus(modifier(sheet.abilities[a] ?? 10))}</span>
                <Checkbox
                  label={t('apps.pnp.sheet.saveProficient')}
                  checked={sheet.saves.includes(a)}
                  onChange={(on) => set('saves', on ? [...sheet.saves, a] : sheet.saves.filter((x) => x !== a))}
                />
              </div>
            ))}
          </div>
        </Block>

        <Block title={t('apps.pnp.sheet.combat')}>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <NumberField label={t('apps.pnp.sheet.ac')} min={0} max={40} value={sheet.ac} onChange={(n) => set('ac', n)} />
            <NumberField label={t('apps.pnp.sheet.hpMax')} min={1} max={999} value={sheet.hp_max} onChange={(n) => set('hp_max', n)} />
            <NumberField label={t('apps.pnp.sheet.hpCurrent')} min={0} max={999} value={sheet.hp} onChange={(n) => set('hp', n)} />
            <NumberField
              label={t('apps.pnp.sheet.initiativeBonus')}
              min={-10}
              max={20}
              value={sheet.initiative_bonus}
              onChange={(n) => set('initiative_bonus', n)}
            />
            <TextField
              label={t('apps.pnp.sheet.speed')}
              value={sheet.speed}
              maxLength={MAX_SHORT}
              placeholder={t('apps.pnp.sheet.speedPlaceholder')}
              onChange={(e) => set('speed', e.target.value)}
            />
            <TextField
              label={t('apps.pnp.sheet.hitDice')}
              value={sheet.hit_dice}
              maxLength={MAX_SHORT}
              placeholder="1d8"
              onChange={(e) => set('hit_dice', e.target.value)}
            />
          </div>
          <p className="text-xs text-muted">
            {t('apps.pnp.sheet.derived', { proficiency: formatBonus(proficiency(sheet.level)), initiative: formatBonus(initiativeModifier(sheet)) })}
          </p>
        </Block>

        <Block title={t('apps.pnp.sheet.skills')}>
          <div className="grid gap-x-4 gap-y-1 sm:grid-cols-2">
            {sortedSkills(t).map(([k, a]) => (
              <div key={k} className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate text-sm">
                  {t(`apps.pnp.skills.${k}`)} <span className="text-xs text-faint">({t(`apps.pnp.abilityShort.${a as Ability}`)})</span>
                </span>
                <span className="w-8 text-right text-xs text-muted tabular-nums">{formatBonus(skillModifier(sheet, k))}</span>
                <SelectField
                  label={t(`apps.pnp.skills.${k}`)}
                  hideLabel
                  className="w-36"
                  value={String(sheet.skills[k] ?? 0)}
                  onChange={(e) => {
                    const v = Number(e.target.value)
                    const skills = { ...sheet.skills }
                    if (v > 0) skills[k] = v
                    else delete skills[k]
                    set('skills', skills)
                  }}
                  options={[
                    { value: '0', label: t('apps.pnp.sheet.untrained') },
                    { value: '1', label: t('apps.pnp.sheet.proficient') },
                    { value: '2', label: t('apps.pnp.sheet.expertise') },
                  ]}
                />
              </div>
            ))}
          </div>
        </Block>

        <Block title={t('apps.pnp.sheet.attacks')}>
          {sheet.attacks.map((a, i) => (
            <div key={a.id} className="grid grid-cols-[1fr_5rem_7rem_auto] items-end gap-2 sm:grid-cols-[1fr_5rem_7rem_1fr_auto]">
              <TextField
                label={t('apps.pnp.sheet.attackName')}
                value={a.name}
                maxLength={MAX_NAME}
                required
                onChange={(e) => setAttack(i, { name: e.target.value })}
              />
              <NumberField label={t('apps.pnp.sheet.attackBonus')} min={-20} max={30} value={a.bonus} onChange={(n) => setAttack(i, { bonus: n })} />
              <TextField
                label={t('apps.pnp.sheet.damage')}
                value={a.damage}
                maxLength={MAX_SHORT}
                placeholder="1d8+3"
                onChange={(e) => setAttack(i, { damage: e.target.value })}
              />
              <TextField
                label={t('apps.pnp.sheet.attackNote')}
                className="col-span-3 sm:col-span-1"
                value={a.note}
                maxLength={MAX_SHORT}
                onChange={(e) => setAttack(i, { note: e.target.value })}
              />
              <IconButton
                icon="trash"
                label={t('apps.pnp.sheet.removeAttack', { name: a.name || '…' })}
                onClick={() =>
                  set(
                    'attacks',
                    sheet.attacks.filter((_, j) => j !== i),
                  )
                }
              />
            </div>
          ))}
          <Button
            variant="secondary"
            className="self-start px-2 py-1 text-xs"
            disabled={sheet.attacks.length >= MAX_ATTACKS}
            onClick={() => set('attacks', [...sheet.attacks, { id: newId(), name: '', bonus: 0, damage: '', note: '' }])}
          >
            <Icon name="plus" size={14} />
            {t('apps.pnp.sheet.addAttack')}
          </Button>
        </Block>

        <Block title={t('apps.pnp.sheet.resources')}>
          <p className="text-xs text-muted">{t('apps.pnp.sheet.resourcesHint')}</p>
          {sheet.resources.map((r, i) => (
            <div key={r.id} className="flex items-end gap-2">
              <TextField
                label={t('apps.pnp.sheet.resourceName')}
                className="flex-1"
                value={r.name}
                maxLength={32}
                required
                onChange={(e) => setResource(i, { name: e.target.value })}
              />
              <NumberField
                label={t('apps.pnp.sheet.resourceMax')}
                className="w-24"
                min={0}
                max={999}
                value={r.max}
                onChange={(n) => setResource(i, { max: n })}
              />
              <IconButton
                icon="trash"
                label={t('apps.pnp.sheet.removeResource', { name: r.name || '…' })}
                onClick={() =>
                  set(
                    'resources',
                    sheet.resources.filter((_, j) => j !== i),
                  )
                }
              />
            </div>
          ))}
          <Button
            variant="secondary"
            className="self-start px-2 py-1 text-xs"
            disabled={sheet.resources.length >= MAX_RESOURCES}
            onClick={() => set('resources', [...sheet.resources, { id: newId(), name: '', current: 1, max: 1 }])}
          >
            <Icon name="plus" size={14} />
            {t('apps.pnp.sheet.addResource')}
          </Button>
        </Block>

        <TextArea label={t('apps.pnp.sheet.notes')} rows={5} maxLength={MAX_NOTES} value={sheet.notes} onChange={(e) => set('notes', e.target.value)} />
      </form>
    </Dialog>
  )
}
