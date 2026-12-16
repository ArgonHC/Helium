// State for dropdown and context menus (see Menu.tsx).

import { useCallback, useState, type MouseEvent as ReactMouseEvent } from 'react'

export type MenuAnchor = { x: number; y: number } | { rect: DOMRect }

export interface MenuState {
  anchor: MenuAnchor | null
  /** Opens at the pointer (contextmenu event) or below the element for keyboard-triggered events. */
  openAt: (e: ReactMouseEvent) => void
  /** Opens below an element (menu buttons). */
  openFrom: (el: HTMLElement) => void
  toggleFrom: (el: HTMLElement) => void
  close: () => void
}

export function useMenu(): MenuState {
  const [anchor, setAnchor] = useState<MenuAnchor | null>(null)
  const openAt = useCallback((e: ReactMouseEvent) => {
    e.preventDefault()
    e.stopPropagation()
    // Keyboard-triggered context menus (Shift+F10, menu key) report 0/0.
    if (e.clientX === 0 && e.clientY === 0 && e.currentTarget instanceof HTMLElement) {
      setAnchor({ rect: e.currentTarget.getBoundingClientRect() })
    } else {
      setAnchor({ x: e.clientX, y: e.clientY })
    }
  }, [])
  const openFrom = useCallback((el: HTMLElement) => setAnchor({ rect: el.getBoundingClientRect() }), [])
  const toggleFrom = useCallback((el: HTMLElement) => setAnchor((cur) => (cur ? null : { rect: el.getBoundingClientRect() })), [])
  const close = useCallback(() => setAnchor(null), [])
  return { anchor, openAt, openFrom, toggleFrom, close }
}
