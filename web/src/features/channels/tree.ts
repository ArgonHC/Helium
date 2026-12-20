// Pure helpers for reordering the channel tree (drag and drop, move up/down).

import type { ChannelPosition } from '../../api/chat'
import { Permission, hasPermission } from '../../api/permissions'
import type { ChannelView } from '../../api/types'

export type DropWhere = 'before' | 'after' | 'inside'

function compare(a: ChannelView, b: ChannelView): number {
  return a.position - b.position || a.name.localeCompare(b.name) || a.id.localeCompare(b.id)
}

/** Children of `parentId` (null = top level) in display order. */
export function siblingsOf(channels: Record<string, ChannelView>, parentId: string | null): ChannelView[] {
  return Object.values(channels)
    .filter((c) => (c.parent_id ?? null) === parentId)
    .sort(compare)
}

function isDescendant(channels: Record<string, ChannelView>, id: string, ancestorId: string): boolean {
  let cur: string | null = id
  const seen = new Set<string>()
  while (cur && !seen.has(cur)) {
    if (cur === ancestorId) return true
    seen.add(cur)
    cur = channels[cur]?.parent_id ?? null
  }
  return false
}

/** The parent a dropped channel would get, or undefined if the drop is invalid. */
export function dropParent(channels: Record<string, ChannelView>, dragId: string, targetId: string, where: DropWhere): string | null | undefined {
  const drag = channels[dragId]
  const target = channels[targetId]
  if (!drag || !target || dragId === targetId) return undefined
  const parentId = where === 'inside' ? target.id : (target.parent_id ?? null)
  // Categories stay at the top level and never get children of their own kind.
  if (drag.kind === 'category' && parentId !== null) return undefined
  if (parentId !== null && channels[parentId]?.kind === 'text' && where === 'inside') return undefined
  // A channel cannot move into its own subtree.
  if (parentId !== null && isDescendant(channels, parentId, dragId)) return undefined
  return parentId
}

/**
 * Computes the position updates for dropping `dragId` before, after or inside
 * `targetId`. Returns null when the drop is invalid or changes nothing.
 */
export function computeMove(channels: Record<string, ChannelView>, dragId: string, targetId: string, where: DropWhere): ChannelPosition[] | null {
  const parentId = dropParent(channels, dragId, targetId, where)
  if (parentId === undefined) return null
  const drag = channels[dragId]
  const list = siblingsOf(channels, parentId).filter((c) => c.id !== dragId)
  let index = list.length
  if (where !== 'inside') {
    const t = list.findIndex((c) => c.id === targetId)
    if (t < 0) return null
    index = where === 'before' ? t : t + 1
  }
  list.splice(index, 0, drag)
  const items: ChannelPosition[] = []
  list.forEach((c, position) => {
    if (c.position !== position || (c.parent_id ?? null) !== parentId) items.push({ id: c.id, parent_id: parentId, position })
  })
  return items.length > 0 ? items : null
}

/** Moves a channel one step up or down among its siblings. */
export function computeStep(channels: Record<string, ChannelView>, id: string, direction: -1 | 1): ChannelPosition[] | null {
  const c = channels[id]
  if (!c) return null
  const list = siblingsOf(channels, c.parent_id ?? null)
  const idx = list.findIndex((x) => x.id === id)
  const neighbour = list[idx + direction]
  if (!neighbour) return null
  return computeMove(channels, id, neighbour.id, direction < 0 ? 'before' : 'after')
}

/**
 * Whether the member may apply a move (the server checks the same): every
 * moved channel needs MANAGE_CHANNELS, and a channel that gets a new parent
 * needs it in the new parent too, or server-wide for the top level.
 */
export function canApplyMove(channels: Record<string, ChannelView>, items: ChannelPosition[] | null, basePerms: number): boolean {
  if (!items) return false
  const manages = (id: string) => hasPermission(channels[id]?.permissions ?? 0, Permission.ManageChannels)
  return items.every((it) => {
    if (!manages(it.id)) return false
    if ((channels[it.id]?.parent_id ?? null) === it.parent_id) return true
    return it.parent_id === null ? hasPermission(basePerms, Permission.ManageChannels) : manages(it.parent_id)
  })
}

/** Whether the member manages any channel (drag and drop is offered then). */
export function managesAnyChannel(channels: Record<string, ChannelView>, basePerms: number): boolean {
  return hasPermission(basePerms, Permission.ManageChannels) || Object.values(channels).some((c) => hasPermission(c.permissions, Permission.ManageChannels))
}
