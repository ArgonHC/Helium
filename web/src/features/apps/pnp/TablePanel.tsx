// The table of a text channel (Pen & Paper app): figures with initiative,
// hit points and conditions, the combat turns, the battle map, the
// characters of the server and the secret rolls.

import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  addPnpFigures,
  clearPnpTable,
  pnpCombat,
  removePnpFigure,
  rollPnpInitiative,
  updatePnpFigure,
  type PnpFigure,
  type PnpFigureUpdate,
  type PnpTable,
} from '../../../api/apps'
import type { Conversation } from '../../../api/chat'
import { ConfirmDialog, Dialog } from '../../../components/Dialog'
import { Checkbox, SelectField } from '../../../components/form'
import { Icon } from '../../../components/icons'
import { Tabs } from '../../../components/Tabs'
import { Button, IconButton, Spinner, TextField } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { displayName, useRealtime } from '../../../stores/realtime'
import { SidePanel } from '../../chat/SidePanel'
import { useAppAllowed } from '../apps'
import { attempt } from './actions'
import { CharactersTab } from './CharactersTab'
import { MapTab } from './MapTab'
import { ColorPicker, Token } from './parts'
import { canControl, COLORS, CONDITIONS, formatBonus, hpShare, MAX_ADD_AT_ONCE, MAX_NAME, PNP_APP, PNP_GM } from './rules'
import { SecretRollsTab } from './SecretRolls'
import { loadTable, sortCharacters, usePnp } from './store'

type TabId = 'combat' | 'map' | 'characters' | 'secret'

export function TablePanel({ conversation, onClose }: { conversation: Conversation; onClose: () => void }) {
  const { t } = useTranslation()
  const channelId = conversation.id
  const [tab, setTab] = useState<TabId>('combat')
  const [error, setError] = useState<string | null>(null)
  const table = usePnp((s) => s.tables[channelId])

  // The panel is keyed by the channel, so this runs once per channel.
  useEffect(() => {
    loadTable(channelId).catch((err: unknown) => setError(apiErrorText(err)))
  }, [channelId])

  return (
    <SidePanel title={t('apps.pnp.table')} closeLabel={t('apps.pnp.closeTable')} onClose={onClose} widthClass="md:w-[26rem] 2xl:w-[32rem]">
      <Tabs
        label={t('apps.pnp.table')}
        value={tab}
        onChange={setTab}
        className="flex-1"
        tabs={[
          { id: 'combat', label: t('apps.pnp.tabs.combat'), icon: 'sword' },
          { id: 'map', label: t('apps.pnp.tabs.map'), icon: 'map' },
          { id: 'characters', label: t('apps.pnp.tabs.characters'), icon: 'users' },
          { id: 'secret', label: t('apps.pnp.tabs.secret'), icon: 'eye' },
        ]}
      >
        {error ? (
          <p className="p-4 text-sm text-danger">{error}</p>
        ) : tab === 'characters' ? (
          <CharactersTab conversation={conversation} table={table} />
        ) : tab === 'secret' ? (
          <SecretRollsTab channelId={channelId} />
        ) : !table ? (
          <div className="flex justify-center p-6">
            <Spinner label={t('app.loading')} />
          </div>
        ) : tab === 'combat' ? (
          <CombatTab channelId={channelId} table={table} />
        ) : (
          <MapTab channelId={channelId} table={table} />
        )}
      </Tabs>
    </SidePanel>
  )
}

function CombatTab({ channelId, table }: { channelId: string; table: PnpTable }) {
  const { t } = useTranslation()
  const gm = useAppAllowed(PNP_APP, PNP_GM)
  const selfId = useRealtime((s) => s.selfId)
  const characters = usePnp((s) => s.characters)
  const [expanded, setExpanded] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const [clearing, setClearing] = useState(false)
  const [busy, setBusy] = useState(false)
  const combat = table.combat
  const current = combat ? table.figures.find((f) => f.id === combat.turn) : undefined
  const myTurn = !!current && !!current.owner_id && current.owner_id === selfId
  const seated = new Set(table.figures.map((f) => f.character_id).filter(Boolean))
  const seatable = sortCharacters(Object.values(characters).filter((c) => !seated.has(c.id) && (gm || c.owner_id === selfId)))
  const [seat, setSeat] = useState('')
  const seatId = seatable.some((c) => c.id === seat) ? seat : (seatable[0]?.id ?? '')
  const ownsNone = Object.values(characters).every((c) => c.owner_id !== selfId)
  const needsInitiative = table.figures.some((f) => f.initiative === null && canControl(f, selfId, gm))

  const run = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    await attempt(fn)
    setBusy(false)
  }

  return (
    <div className="flex flex-col gap-3 p-3">
      <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface-2 p-2">
        {combat ? (
          <>
            <p className="flex min-w-0 items-center gap-1.5 text-sm">
              <Icon name="sword" size={16} className="shrink-0 text-accent" />
              <span className="shrink-0 font-semibold">{t('apps.pnp.combat.round', { round: combat.round })}</span>
              <span className="min-w-0 truncate text-muted">
                · {current ? t('apps.pnp.combat.turn', { name: current.name }) : t('apps.pnp.combat.hiddenTurn')}
              </span>
            </p>
            {(gm || myTurn) && (
              <div className="flex flex-wrap items-center gap-1.5">
                {gm && (
                  <IconButton
                    icon="chevronLeft"
                    size="sm"
                    label={t('apps.pnp.combat.previous')}
                    disabled={busy}
                    onClick={() => void run(() => pnpCombat(channelId, 'previous'))}
                  />
                )}
                <Button variant="secondary" className="px-2 py-1 text-xs" disabled={busy} onClick={() => void run(() => pnpCombat(channelId, 'next'))}>
                  {myTurn && !gm ? t('apps.pnp.combat.endTurn') : t('apps.pnp.combat.next')}
                  <Icon name="chevronRight" size={14} />
                </Button>
                {gm && (
                  <Button variant="ghost" className="ml-auto px-2 py-1 text-xs" disabled={busy} onClick={() => void run(() => pnpCombat(channelId, 'end'))}>
                    {t('apps.pnp.combat.end')}
                  </Button>
                )}
              </div>
            )}
          </>
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            <span className="min-w-0 flex-1 text-xs text-muted">{t(gm ? 'apps.pnp.combat.idleGm' : 'apps.pnp.combat.idle')}</span>
            {gm && (
              <Button className="px-2 py-1 text-xs" disabled={busy || table.figures.length === 0} onClick={() => void run(() => pnpCombat(channelId, 'start'))}>
                <Icon name="sword" size={14} />
                {t('apps.pnp.combat.start')}
              </Button>
            )}
          </div>
        )}
      </div>

      {needsInitiative && (
        <Button variant="secondary" className="self-start px-2 py-1 text-xs" disabled={busy} onClick={() => void run(() => rollPnpInitiative(channelId))}>
          <Icon name="dice" size={14} />
          {t(gm ? 'apps.pnp.combat.rollMissing' : 'apps.pnp.combat.rollOwn')}
        </Button>
      )}

      {table.figures.length === 0 ? (
        <p className="rounded-lg border border-dashed border-border p-4 text-center text-sm text-muted">{t('apps.pnp.figures.empty')}</p>
      ) : (
        <ol className="flex flex-col gap-1.5" aria-label={t('apps.pnp.figures.list')}>
          {table.figures.map((f) => (
            <FigureRow
              key={f.id}
              channelId={channelId}
              figure={f}
              active={combat?.turn === f.id}
              editable={canControl(f, selfId, gm)}
              gm={gm}
              expanded={expanded === f.id}
              onToggle={() => setExpanded(expanded === f.id ? null : f.id)}
            />
          ))}
        </ol>
      )}

      {(gm || seatable.length > 0 || ownsNone) && (
        <div className="flex flex-col gap-2 border-t border-border pt-3">
          {seatable.length > 0 && (
            <form
              className="flex items-end gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                if (seatId) void run(() => addPnpFigures(channelId, { character_id: seatId }))
              }}
            >
              <SelectField
                label={t('apps.pnp.figures.seat')}
                className="min-w-0 flex-1"
                value={seatId}
                onChange={(e) => setSeat(e.target.value)}
                options={seatable.map((c) => ({ value: c.id, label: gm && c.owner_id !== selfId ? `${c.name} (${ownerName(c.owner_id)})` : c.name }))}
              />
              <Button type="submit" variant="secondary" disabled={busy || !seatId}>
                {t('apps.pnp.figures.join')}
              </Button>
            </form>
          )}
          {seatable.length === 0 && !gm && ownsNone && <p className="text-xs text-muted">{t('apps.pnp.figures.noCharacter')}</p>}
          {gm && (
            <div className="flex flex-wrap gap-2">
              <Button variant="secondary" onClick={() => setAdding(true)}>
                <Icon name="plus" size={16} />
                {t('apps.pnp.figures.addNpc')}
              </Button>
              <Button variant="ghost" onClick={() => setClearing(true)} disabled={table.figures.length === 0 && !table.map}>
                <Icon name="trash" size={16} />
                {t('apps.pnp.figures.clear')}
              </Button>
            </div>
          )}
        </div>
      )}
      {adding && <AddFigureDialog channelId={channelId} onClose={() => setAdding(false)} />}
      {clearing && (
        <ConfirmDialog
          title={t('apps.pnp.figures.clearTitle')}
          message={t('apps.pnp.figures.clearText')}
          confirmLabel={t('apps.pnp.figures.clear')}
          onConfirm={() => clearPnpTable(channelId)}
          onClose={() => setClearing(false)}
        />
      )}
    </div>
  )
}

function ownerName(userId: string): string {
  return displayName(useRealtime.getState().users[userId])
}

function HpBar({ figure }: { figure: PnpFigure }) {
  const { t } = useTranslation()
  const share = hpShare(figure)
  const tone = figure.health === 'down' ? 'bg-danger' : figure.health === 'bloodied' ? 'bg-warning' : 'bg-success'
  return (
    <span className="flex min-w-0 flex-1 items-center gap-2">
      <span className="h-1.5 min-w-10 flex-1 overflow-hidden rounded-full bg-surface-3" aria-hidden="true">
        <span
          className={`block h-full ${tone}`}
          style={{
            width: `${Math.round((share ?? (figure.health === 'down' ? 0 : figure.health === 'unhurt' ? 1 : figure.health === 'injured' ? 0.75 : 0.4)) * 100)}%`,
          }}
        />
      </span>
      <span className="shrink-0 text-xs tabular-nums text-muted">
        {figure.hp !== null && figure.hp_max !== null
          ? t('apps.pnp.figures.hp', { hp: figure.hp, max: figure.hp_max }) + (figure.hp_temp ? ` +${figure.hp_temp}` : '')
          : t(`apps.pnp.health.${figure.health}`)}
      </span>
    </span>
  )
}

function FigureRow({
  channelId,
  figure: f,
  active,
  editable,
  gm,
  expanded,
  onToggle,
}: {
  channelId: string
  figure: PnpFigure
  active: boolean
  editable: boolean
  gm: boolean
  expanded: boolean
  onToggle: () => void
}) {
  const { t } = useTranslation()
  const owner = useRealtime((s) => (f.owner_id ? s.users[f.owner_id] : undefined))
  const [amount, setAmount] = useState('')
  // The typed initiative while it differs from the table's.
  const [draft, setDraft] = useState<string | null>(null)
  const initiative = draft ?? f.initiative?.toString() ?? ''
  const [removing, setRemoving] = useState(false)
  const update = (u: PnpFigureUpdate) => attempt(() => updatePnpFigure(channelId, f.id, u))
  const hp = (sign: 1 | -1) => {
    const n = parseInt(amount, 10)
    if (!Number.isFinite(n) || n <= 0) return
    void update({ hp_delta: sign * n }).then((ok) => ok && setAmount(''))
  }
  const saveInitiative = (e?: FormEvent) => {
    e?.preventDefault()
    if (draft === null) return
    const n = parseInt(draft, 10)
    const done = () => setDraft(null)
    if (draft.trim() === '') void (f.initiative === null ? done() : update({ clear_initiative: true }).then(done))
    else if (Number.isFinite(n) && n !== f.initiative) void update({ initiative: n }).then(done)
    else done()
  }
  const toggleCondition = (c: string) => {
    const next = f.conditions.includes(c) ? f.conditions.filter((x) => x !== c) : [...f.conditions, c]
    void update({ conditions: next })
  }

  return (
    <li
      aria-current={active ? 'step' : undefined}
      className={`rounded-lg border ${active ? 'border-accent bg-accent/10' : 'border-border bg-surface'} ${f.hidden ? 'border-dashed' : ''}`}
    >
      <button type="button" onClick={onToggle} aria-expanded={expanded} className="flex w-full items-center gap-2 p-2 text-left">
        <Token name={f.name} color={f.color} size={30} down={f.health === 'down'} />
        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="flex min-w-0 items-center gap-1.5">
            <span className="truncate text-sm font-medium">{f.name}</span>
            {f.hidden && <Icon name="eye" size={12} className="shrink-0 text-warning" />}
            {owner && <span className="truncate text-[11px] text-faint">{displayName(owner)}</span>}
          </span>
          <span className="flex items-center gap-2">
            <HpBar figure={f} />
            {f.ac !== null && (
              <span className="flex shrink-0 items-center gap-0.5 text-xs text-muted" title={t('apps.pnp.sheet.ac')}>
                <Icon name="shield" size={12} />
                {f.ac}
              </span>
            )}
          </span>
          {f.conditions.length > 0 && (
            <span className="flex flex-wrap gap-1">
              {f.conditions.map((c) => (
                <span key={c} className="rounded bg-warning/15 px-1 text-[10px] font-medium text-warning">
                  {t(`apps.pnp.conditions.${c}`)}
                </span>
              ))}
            </span>
          )}
        </span>
        <span
          className={`flex h-8 w-8 shrink-0 flex-col items-center justify-center rounded-md text-sm font-bold tabular-nums ${f.initiative === null ? 'bg-surface-3 text-faint' : 'bg-surface-3'}`}
          title={t('apps.pnp.figures.initiative')}
        >
          {f.initiative ?? '–'}
        </span>
      </button>
      {expanded && (
        <div className="flex flex-col gap-2 border-t border-border p-2">
          {editable ? (
            <>
              <div className="flex items-end gap-1.5">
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
              </div>
              <form onSubmit={saveInitiative} className="flex items-end gap-2">
                <TextField
                  label={t('apps.pnp.figures.initiative')}
                  type="number"
                  min={-20}
                  max={60}
                  className="w-20"
                  value={initiative}
                  onChange={(e) => setDraft(e.target.value)}
                  onBlur={() => saveInitiative()}
                />
                <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-2 pb-2 text-xs text-muted">
                  <span>{t('apps.pnp.figures.initBonus', { bonus: formatBonus(f.init_bonus) })}</span>
                  <button
                    type="button"
                    className="flex items-center gap-1 text-accent hover:underline"
                    onClick={() => void attempt(() => rollPnpInitiative(channelId, [f.id]))}
                  >
                    <Icon name="dice" size={12} />
                    {t('apps.pnp.figures.rollInitiative')}
                  </button>
                </span>
              </form>
              <fieldset className="flex flex-wrap gap-1">
                <legend className="mb-1 text-[11px] font-semibold tracking-wide text-muted uppercase">{t('apps.pnp.sheet.conditions')}</legend>
                {CONDITIONS.map((c) => {
                  const on = f.conditions.includes(c)
                  return (
                    <button
                      key={c}
                      type="button"
                      aria-pressed={on}
                      onClick={() => toggleCondition(c)}
                      className={`rounded px-1.5 py-0.5 text-[11px] ${on ? 'bg-warning/20 font-medium text-warning' : 'bg-surface-3 text-muted hover:text-text'}`}
                    >
                      {t(`apps.pnp.conditions.${c}`)}
                    </button>
                  )
                })}
              </fieldset>
              <div className="flex flex-wrap gap-2">
                {gm && (
                  <Button variant="ghost" className="px-2 py-1 text-xs" onClick={() => void update({ hidden: !f.hidden })}>
                    <Icon name="eye" size={14} />
                    {t(f.hidden ? 'apps.pnp.figures.reveal' : 'apps.pnp.figures.hide')}
                  </Button>
                )}
                <Button variant="ghost" className="ml-auto px-2 py-1 text-xs text-danger" onClick={() => setRemoving(true)}>
                  <Icon name="trash" size={14} />
                  {t('apps.pnp.figures.remove')}
                </Button>
              </div>
            </>
          ) : (
            <p className="text-xs text-muted">{t('apps.pnp.figures.readOnly')}</p>
          )}
        </div>
      )}
      {removing && (
        <ConfirmDialog
          title={t('apps.pnp.figures.removeTitle', { name: f.name })}
          message={t('apps.pnp.figures.removeText')}
          confirmLabel={t('apps.pnp.figures.remove')}
          onConfirm={() => removePnpFigure(channelId, f.id)}
          onClose={() => setRemoving(false)}
        />
      )}
    </li>
  )
}

function AddFigureDialog({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  const [hp, setHp] = useState('7')
  const [ac, setAc] = useState('12')
  const [bonus, setBonus] = useState('0')
  const [count, setCount] = useState('1')
  const [size, setSize] = useState('1')
  const [color, setColor] = useState(COLORS[6])
  const [hidden, setHidden] = useState(true)
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    const ok = await attempt(() =>
      addPnpFigures(channelId, {
        name: name.trim(),
        hp_max: parseInt(hp, 10),
        ac: parseInt(ac, 10),
        init_bonus: parseInt(bonus, 10) || 0,
        count: parseInt(count, 10) || 1,
        size: parseInt(size, 10) || 1,
        color,
        hidden,
      }),
    )
    setBusy(false)
    if (ok) onClose()
  }
  return (
    <Dialog
      title={t('apps.pnp.figures.addTitle')}
      description={t('apps.pnp.figures.addText')}
      onClose={onClose}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" form="pnp-add-figure" busy={busy} disabled={!name.trim()}>
            {t('apps.pnp.figures.add')}
          </Button>
        </>
      }
    >
      <form id="pnp-add-figure" onSubmit={(e) => void submit(e)} className="grid grid-cols-2 gap-3 sm:grid-cols-3">
        <TextField
          label={t('apps.pnp.figures.name')}
          className="col-span-2 sm:col-span-3"
          value={name}
          maxLength={MAX_NAME}
          required
          data-autofocus
          onChange={(e) => setName(e.target.value)}
        />
        <TextField label={t('apps.pnp.sheet.hpMax')} type="number" min={1} max={999} required value={hp} onChange={(e) => setHp(e.target.value)} />
        <TextField label={t('apps.pnp.sheet.ac')} type="number" min={0} max={40} required value={ac} onChange={(e) => setAc(e.target.value)} />
        <TextField label={t('apps.pnp.figures.initBonusLabel')} type="number" min={-10} max={20} value={bonus} onChange={(e) => setBonus(e.target.value)} />
        <TextField
          label={t('apps.pnp.figures.count')}
          type="number"
          min={1}
          max={MAX_ADD_AT_ONCE}
          value={count}
          onChange={(e) => setCount(e.target.value)}
          hint={t('apps.pnp.figures.countHint')}
        />
        <SelectField
          label={t('apps.pnp.figures.size')}
          value={size}
          onChange={(e) => setSize(e.target.value)}
          options={[1, 2, 3, 4].map((n) => ({ value: String(n), label: t(`apps.pnp.figures.sizes.${n}`) }))}
        />
        <div className="col-span-2 sm:col-span-3">
          <ColorPicker label={t('apps.pnp.figures.color')} value={color} onChange={setColor} />
        </div>
        <Checkbox
          className="col-span-2 sm:col-span-3"
          label={t('apps.pnp.figures.hidden')}
          description={t('apps.pnp.figures.hiddenHint')}
          checked={hidden}
          onChange={setHidden}
        />
      </form>
    </Dialog>
  )
}
