// Pen & Paper state: the characters of the server (loaded while the app is
// enabled, kept current by pnp.characters), the tables of the channels the
// member opened (pnp.table), secret rolls, and the own active character
// (used by "/roll stealth"; stored per device).

import { create } from 'zustand'
import { getPnpTable, listPnpCharacters, listPnpSecretRolls, type PnpCharacter, type PnpSecretRoll, type PnpTable } from '../../../api/apps'
import { socket } from '../../../api/socket'
import { useRealtime } from '../../../stores/realtime'
import { appAllowed } from '../apps'
import { parsePnpSettings, PNP_APP, PNP_GM, type PnpSettings } from './rules'

const ACTIVE_KEY = 'helium.pnp.activeCharacter'
/** Secret rolls shown above the composer, per channel. */
const RECENT_SECRET = 3

interface PnpState {
  characters: Record<string, PnpCharacter>
  charactersLoaded: boolean
  /** Tables by channel id (loaded when opened, then kept current). */
  tables: Record<string, PnpTable>
  /** Secret rolls by channel id, newest first (loaded with the panel). */
  secretRolls: Record<string, PnpSecretRoll[]>
  /** Secret rolls that arrived in this session, newest first, per channel. */
  recentSecret: Record<string, PnpSecretRoll[]>
  activeCharacter: string | null
}

function storedActive(): string | null {
  try {
    return localStorage.getItem(ACTIVE_KEY)
  } catch {
    return null
  }
}

export const usePnp = create<PnpState>(() => ({
  characters: {},
  charactersLoaded: false,
  tables: {},
  secretRolls: {},
  recentSecret: {},
  activeCharacter: storedActive(),
}))

function enabled(): boolean {
  return !!useRealtime.getState().apps[PNP_APP]
}

let generation = 0

/** Reloads the characters and the opened tables, or clears all while the app is off. */
export function reloadPnp(): void {
  const gen = ++generation
  if (!enabled()) {
    usePnp.setState({ characters: {}, charactersLoaded: false, tables: {}, secretRolls: {}, recentSecret: {} })
    return
  }
  listPnpCharacters().then(
    (list) => {
      if (gen !== generation) return
      usePnp.setState({ characters: Object.fromEntries(list.map((c) => [c.id, c])), charactersLoaded: true })
    },
    (err: unknown) => console.warn('loading characters failed', err),
  )
  for (const channelId of Object.keys(usePnp.getState().tables)) void loadTable(channelId)
  for (const channelId of Object.keys(usePnp.getState().secretRolls)) void loadSecretRolls(channelId)
}

/** Loads the table of a channel (opening the panel). */
export async function loadTable(channelId: string): Promise<void> {
  const table = await getPnpTable(channelId)
  usePnp.setState((s) => ({ tables: { ...s.tables, [channelId]: table } }))
}

export async function loadSecretRolls(channelId: string): Promise<void> {
  const rolls = await listPnpSecretRolls(channelId)
  usePnp.setState((s) => ({ secretRolls: { ...s.secretRolls, [channelId]: rolls } }))
}

export function setActiveCharacter(id: string | null): void {
  try {
    if (id) localStorage.setItem(ACTIVE_KEY, id)
    else localStorage.removeItem(ACTIVE_KEY)
  } catch {
    // Private mode: keep it for this session only.
  }
  usePnp.setState({ activeCharacter: id })
}

/** Hides a secret roll shown above the composer. */
export function dismissSecretRoll(channelId: string, id: string): void {
  usePnp.setState((s) => ({ recentSecret: { ...s.recentSecret, [channelId]: (s.recentSecret[channelId] ?? []).filter((r) => r.id !== id) } }))
}

/** Applies a changed or deleted character. */
export function applyCharacter(c: PnpCharacter | undefined, deleted?: string): void {
  usePnp.setState((s) => {
    const characters = { ...s.characters }
    if (c) characters[c.id] = c
    if (deleted) delete characters[deleted]
    return { characters }
  })
}

// The realtime store applies ready/apps.update first (connection.ts).
socket.events.on('ready', () => queueMicrotask(reloadPnp))
socket.events.on('apps.update', () => queueMicrotask(reloadPnp))
socket.events.on('pnp.characters', ({ character, deleted }) => applyCharacter(character, deleted))
socket.events.on('pnp.table', ({ table }) => {
  usePnp.setState((s) => ({ tables: { ...s.tables, [table.channel_id]: table } }))
})
socket.events.on('pnp.secret_roll', ({ roll }) => {
  usePnp.setState((s) => {
    const loaded = s.secretRolls[roll.channel_id]
    const recent = [roll, ...(s.recentSecret[roll.channel_id] ?? []).filter((r) => r.id !== roll.id)].slice(0, RECENT_SECRET)
    return {
      recentSecret: { ...s.recentSecret, [roll.channel_id]: recent },
      ...(loaded ? { secretRolls: { ...s.secretRolls, [roll.channel_id]: [roll, ...loaded.filter((r) => r.id !== roll.id)] } } : {}),
    }
  })
})

/** The Pen & Paper settings while the app is enabled, else null. */
export function usePnpSettings(): PnpSettings | null {
  const settings = useRealtime((s) => s.apps[PNP_APP]?.settings)
  const on = useRealtime((s) => !!s.apps[PNP_APP])
  return on ? parsePnpSettings(settings) : null
}

/** Whether the signed-in member is a game master. */
export function isGameMaster(): boolean {
  const s = useRealtime.getState()
  const self = s.selfId ? s.users[s.selfId] : undefined
  const timedOut = !!self?.timeout_until && Date.parse(self.timeout_until) > Date.now()
  return appAllowed(s.apps[PNP_APP], PNP_GM, self?.role_ids ?? [], s.permissions, timedOut)
}

/** Characters sorted by name. */
export function sortCharacters(list: PnpCharacter[]): PnpCharacter[] {
  return [...list].sort((a, b) => a.name.localeCompare(b.name))
}

/** The active character of the member: the chosen one, else their only one. */
export function activeCharacterOf(state: Pick<PnpState, 'characters' | 'activeCharacter'>, selfId: string | null): PnpCharacter | null {
  if (!selfId) return null
  const mine = Object.values(state.characters).filter((c) => c.owner_id === selfId)
  const chosen = state.activeCharacter ? mine.find((c) => c.id === state.activeCharacter) : undefined
  if (chosen) return chosen
  return mine.length === 1 ? mine[0] : null
}

export function useActiveCharacter(): PnpCharacter | null {
  const selfId = useRealtime((s) => s.selfId)
  const characters = usePnp((s) => s.characters)
  const active = usePnp((s) => s.activeCharacter)
  return activeCharacterOf({ characters, activeCharacter: active }, selfId)
}
