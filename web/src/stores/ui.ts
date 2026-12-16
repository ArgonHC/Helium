// UI state shared between distant components: the open modal, the settings
// dialog, panel visibility and collapsed channel categories.

import { create } from 'zustand'
import type { ChannelKind } from '../api/types'

export type SettingsTab = 'account' | 'security' | 'audio' | 'video' | 'notifications'

export type Modal =
  | { kind: 'profile'; userId: string }
  | { kind: 'kick'; userId: string }
  | { kind: 'ban'; userId: string }
  | { kind: 'move'; userId: string }
  | { kind: 'createChannel'; parentId: string | null; channelKind?: ChannelKind; temporary?: boolean }
  | { kind: 'editChannel'; channelId: string }
  | { kind: 'deleteChannel'; channelId: string }

const STORAGE_KEY = 'helium.ui'

interface Persisted {
  collapsed: Record<string, true>
  membersVisible: boolean
}

function load(): Persisted {
  try {
    const raw = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null') as Partial<Persisted> | null
    const collapsed: Record<string, true> = {}
    if (raw && raw.collapsed && typeof raw.collapsed === 'object') {
      for (const id of Object.keys(raw.collapsed).slice(0, 500)) collapsed[id] = true
    }
    return { collapsed, membersVisible: raw?.membersVisible !== false }
  } catch {
    return { collapsed: {}, membersVisible: true }
  }
}

function save(p: Persisted): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(p))
  } catch {
    // Storage disabled: the layout applies to this tab only.
  }
}

interface UiState extends Persisted {
  modal: Modal | null
  settings: SettingsTab | null
  /** Mobile layout: the channel sidebar is shown over the content. */
  sidebarOpen: boolean
  openModal: (m: Modal) => void
  closeModal: () => void
  openSettings: (tab?: SettingsTab) => void
  closeSettings: () => void
  toggleCollapsed: (categoryId: string) => void
  toggleMembers: () => void
  setSidebarOpen: (open: boolean) => void
}

export const useUi = create<UiState>((set, get) => ({
  ...load(),
  modal: null,
  settings: null,
  sidebarOpen: false,
  openModal: (modal) => set({ modal }),
  closeModal: () => set({ modal: null }),
  openSettings: (tab = 'account') => set({ settings: tab }),
  closeSettings: () => set({ settings: null }),
  toggleCollapsed(categoryId) {
    const collapsed = { ...get().collapsed }
    if (collapsed[categoryId]) delete collapsed[categoryId]
    else collapsed[categoryId] = true
    set({ collapsed })
    save({ collapsed, membersVisible: get().membersVisible })
  },
  toggleMembers() {
    const membersVisible = !get().membersVisible
    set({ membersVisible })
    save({ collapsed: get().collapsed, membersVisible })
  },
  setSidebarOpen: (sidebarOpen) => set({ sidebarOpen }),
}))
