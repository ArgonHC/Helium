// Transient notifications shown in the corner of the app.

import { create } from 'zustand'
import { randomId } from '../lib/id'

export type ToastTone = 'info' | 'success' | 'warning' | 'error'

export interface Toast {
  id: string
  tone: ToastTone
  /** Translation key (rendered with `values`). */
  message: string
  values?: Record<string, string | number>
  action?: { label: string; run: () => void }
  /** Milliseconds; 0 keeps the toast until dismissed. */
  duration: number
}

interface ToastState {
  toasts: Toast[]
  push: (t: Omit<Toast, 'id' | 'duration'> & { duration?: number; id?: string }) => string
  dismiss: (id: string) => void
}

const timers = new Map<string, ReturnType<typeof setTimeout>>()

export const useToasts = create<ToastState>((set, get) => ({
  toasts: [],
  push(t) {
    const id = t.id ?? randomId(6)
    const toast: Toast = { duration: t.tone === 'error' ? 8000 : 5000, ...t, id }
    set({ toasts: [...get().toasts.filter((x) => x.id !== id), toast].slice(-5) })
    clearTimeout(timers.get(id))
    if (toast.duration > 0) timers.set(id, setTimeout(() => get().dismiss(id), toast.duration))
    return id
  },
  dismiss(id) {
    clearTimeout(timers.get(id))
    timers.delete(id)
    set({ toasts: get().toasts.filter((t) => t.id !== id) })
  },
}))

export function toast(message: string, tone: ToastTone = 'info', values?: Record<string, string | number>): string {
  return useToasts.getState().push({ message, tone, values })
}
