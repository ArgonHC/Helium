// UI state shared between distant components: the open modal, the settings
// dialog, the member list layout and collapsed channel categories.

import { create } from 'zustand'
import type { ChannelKind } from '../api/types'

export type SettingsTab = 'account' | 'security' | 'appearance' | 'audio' | 'video' | 'notifications' | 'downloads' | 'wow'

export type Modal =
  | { kind: 'profile'; userId: string }
  | { kind: 'kick'; userId: string }
  | { kind: 'ban'; userId: string }
  | { kind: 'timeout'; userId: string }
  | { kind: 'move'; userId: string }
  | { kind: 'createChannel'; parentId: string | null; channelKind?: ChannelKind; temporary?: boolean }
  | { kind: 'editChannel'; channelId: string; tab?: 'general' | 'voice' | 'permissions' }
  | { kind: 'deleteChannel'; channelId: string }
  | { kind: 'switcher' }
  | { kind: 'shortcuts' }
  | { kind: 'signOut' }

const STORAGE_KEY = 'helium.ui'

interface Persisted {
  collapsed: Record<string, true>
  /** Large screens: the member list shows avatars only. */
  membersCompact: boolean
  /** The dashboard's hint about the desktop and mobile apps was closed. */
  appHintClosed: boolean
}

function load(): Persisted {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null') as Partial<Persisted> | null
    const collapsed: Record<string, true> = {}
    if (raw && raw.collapsed && typeof raw.collapsed === 'object') {
      for (const id of Object.keys(raw.collapsed).slice(0, 500)) collapsed[id] = true
    }
    return { collapsed, membersCompact: raw?.membersCompact === true, appHintClosed: raw?.appHintClosed === true }
  } catch {
    return { collapsed: {}, membersCompact: false, appHintClosed: false }
  }
}

function save({ collapsed, membersCompact, appHintClosed }: Persisted): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify({ collapsed, membersCompact, appHintClosed }))
  } catch {
    // Storage disabled: the layout applies to this tab only.
  }
}

interface UiState extends Persisted {
  modal: Modal | null
  settings: SettingsTab | null
  /** Mobile layout: the channel sidebar is shown over the content. */
  sidebarOpen: boolean
  /** Small screens: the member list is shown over the content. */
  membersOpen: boolean
  openModal: (m: Modal) => void
  closeModal: () => void
  openSettings: (tab?: SettingsTab) => void
  closeSettings: () => void
  toggleCollapsed: (categoryId: string) => void
  setMembersCompact: (compact: boolean) => void
  closeAppHint: () => void
  setSidebarOpen: (open: boolean) => void
  setMembersOpen: (open: boolean) => void
}

export const useUi = create<UiState>((set, get) => ({
  ...load(),
  modal: null,
  settings: null,
  sidebarOpen: false,
  membersOpen: false,
  openModal: (modal) => set({ modal }),
  closeModal: () => set({ modal: null }),
  openSettings: (tab = 'account') => set({ settings: tab }),
  closeSettings: () => set({ settings: null }),
  toggleCollapsed(categoryId) {
    const collapsed = { ...get().collapsed }
    if (collapsed[categoryId]) delete collapsed[categoryId]
    else collapsed[categoryId] = true
    set({ collapsed })
    save(get())
  },
  setMembersCompact(membersCompact) {
    set({ membersCompact })
    save(get())
  },
  closeAppHint() {
    set({ appHintClosed: true })
    save(get())
  },
  setSidebarOpen: (sidebarOpen) => set({ sidebarOpen, membersOpen: sidebarOpen ? false : get().membersOpen }),
  setMembersOpen: (membersOpen) => set({ membersOpen, sidebarOpen: membersOpen ? false : get().sidebarOpen }),
}))
