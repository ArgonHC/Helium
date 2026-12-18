// Dropdown and context menus with keyboard navigation (arrow keys, Home,
// End, Escape). Menus are positioned at the pointer or below their button
// and kept inside the viewport.

import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Icon, type IconName } from './icons'
import type { MenuAnchor } from './useMenu'

const MenuContext = createContext<() => void>(() => undefined)

const ITEM_SELECTOR = '[role="menuitem"]:not([disabled]),[role="menuitemcheckbox"]:not([disabled]),[role="menuitemradio"]:not([disabled])'

export interface MenuProps {
  anchor: MenuAnchor
  onClose: () => void
  label: string
  children: ReactNode
  /** Pointer presses inside this element do not close the menu (its toggle button). */
  ignore?: HTMLElement | null
  width?: string
}

export function Menu({ anchor, onClose, label, children, ignore, width = 'w-56' }: MenuProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [opener] = useState<Element | null>(() => (typeof document !== 'undefined' ? document.activeElement : null))
  const closeRef = useRef(onClose)
  useEffect(() => {
    closeRef.current = onClose
  }, [onClose])

  // Place the menu, flipping it when it would leave the viewport.
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const w = el.offsetWidth
    const h = el.offsetHeight
    const vw = window.innerWidth
    const vh = window.innerHeight
    let x: number
    let y: number
    if ('rect' in anchor) {
      x = anchor.rect.left
      y = anchor.rect.bottom + 4
      if (y + h > vh - 8) y = Math.max(8, anchor.rect.top - h - 4)
      if (x + w > vw - 8) x = Math.max(8, anchor.rect.right - w)
    } else {
      x = anchor.x
      y = anchor.y
      if (x + w > vw - 8) x = Math.max(8, x - w)
      if (y + h > vh - 8) y = Math.max(8, vh - h - 8)
    }
    el.style.left = `${Math.round(x)}px`
    el.style.top = `${Math.round(y)}px`
    el.style.visibility = 'visible'
  }, [anchor])

  useEffect(() => {
    const el = ref.current
    el?.querySelector<HTMLElement>(ITEM_SELECTOR)?.focus()
    const onPointer = (e: PointerEvent) => {
      const target = e.target as Node
      if (el?.contains(target) || ignore?.contains(target)) return
      closeRef.current()
    }
    const onScroll = (e: Event) => {
      if (el && e.target instanceof Node && el.contains(e.target)) return
      closeRef.current()
    }
    const onResize = () => closeRef.current()
    document.addEventListener('pointerdown', onPointer, true)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onResize)
    window.addEventListener('blur', onResize)
    return () => {
      document.removeEventListener('pointerdown', onPointer, true)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onResize)
      window.removeEventListener('blur', onResize)
      // Return focus to the opener if the menu had it (keyboard use).
      if (el?.contains(document.activeElement) || document.activeElement === document.body) {
        if (opener instanceof HTMLElement && opener.isConnected) opener.focus()
      }
    }
  }, [ignore, opener])

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const el = ref.current
    if (!el) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      onClose()
      return
    }
    if (e.key === 'Tab') {
      onClose()
      return
    }
    // Sliders and inputs inside the menu keep their arrow keys.
    if (e.target instanceof HTMLInputElement) return
    const items = [...el.querySelectorAll<HTMLElement>(ITEM_SELECTOR)]
    if (items.length === 0) return
    const idx = items.indexOf(document.activeElement as HTMLElement)
    let next = -1
    if (e.key === 'ArrowDown') next = idx < 0 ? 0 : (idx + 1) % items.length
    else if (e.key === 'ArrowUp') next = idx <= 0 ? items.length - 1 : idx - 1
    else if (e.key === 'Home') next = 0
    else if (e.key === 'End') next = items.length - 1
    if (next >= 0) {
      e.preventDefault()
      items[next].focus()
    }
  }

  return (
    <MenuContext.Provider value={onClose}>
      <div
        ref={ref}
        role="menu"
        aria-label={label}
        tabIndex={-1}
        onKeyDown={onKeyDown}
        onContextMenu={(e) => e.preventDefault()}
        style={{ position: 'fixed', left: 0, top: 0, visibility: 'hidden' }}
        className={`z-50 max-h-[80vh] overflow-y-auto rounded-lg border border-border bg-surface-2 p-1 text-sm shadow-xl focus:outline-none ${width}`}
      >
        {children}
      </div>
    </MenuContext.Provider>
  )
}

export interface MenuItemProps {
  label: string
  onSelect: () => void
  icon?: IconName
  tone?: 'default' | 'danger'
  disabled?: boolean
  hint?: string
  /** Keep the menu open after selecting (e.g. toggles). */
  keepOpen?: boolean
}

export function MenuItem({ label, onSelect, icon, tone = 'default', disabled = false, hint, keepOpen = false }: MenuItemProps) {
  const close = useContext(MenuContext)
  return (
    <button
      type="button"
      role="menuitem"
      tabIndex={-1}
      disabled={disabled}
      onClick={() => {
        if (!keepOpen) close()
        onSelect()
      }}
      className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left focus:outline-none disabled:opacity-40 ${tone === 'danger' ? 'text-danger hover:bg-danger/15 focus:bg-danger/15' : 'hover:bg-surface-3 focus:bg-surface-3'}`}
    >
      {icon && <Icon name={icon} size={16} />}
      <span className="flex-1 truncate">{label}</span>
      {hint && <span className="text-xs text-faint">{hint}</span>}
    </button>
  )
}

export function MenuCheckboxItem({ label, checked, onChange, disabled = false }: { label: string; checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean }) {
  return (
    <button
      type="button"
      role="menuitemcheckbox"
      aria-checked={checked}
      tabIndex={-1}
      disabled={disabled}
      onClick={() => onChange(!checked)}
      className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left hover:bg-surface-3 focus:bg-surface-3 focus:outline-none disabled:opacity-40"
    >
      <span className={`flex h-4 w-4 items-center justify-center rounded border ${checked ? 'border-accent bg-accent text-white' : 'border-border'}`} aria-hidden="true">
        {checked && <Icon name="check" size={12} strokeWidth={3} />}
      </span>
      <span className="flex-1 truncate">{label}</span>
    </button>
  )
}

export function MenuRadioItem({ label, checked, onSelect, hint }: { label: string; checked: boolean; onSelect: () => void; hint?: string }) {
  const close = useContext(MenuContext)
  return (
    <button
      type="button"
      role="menuitemradio"
      aria-checked={checked}
      tabIndex={-1}
      onClick={() => {
        close()
        onSelect()
      }}
      className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left hover:bg-surface-3 focus:bg-surface-3 focus:outline-none"
    >
      <span className={`flex h-4 w-4 shrink-0 items-center justify-center rounded-full border ${checked ? 'border-accent' : 'border-border'}`} aria-hidden="true">
        {checked && <span className="h-2 w-2 rounded-full bg-accent" />}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate">{label}</span>
        {hint && <span className="block truncate text-xs text-faint">{hint}</span>}
      </span>
    </button>
  )
}

/** Labelled group of menu items. */
export function MenuGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label}>
      <p aria-hidden="true" className="px-2 pt-1.5 pb-1 text-[11px] font-semibold tracking-wide text-faint uppercase">
        {label}
      </p>
      {children}
    </div>
  )
}

export function MenuSeparator() {
  return <div role="separator" className="my-1 h-px bg-border" />
}

/** Non-interactive heading or custom content (e.g. a volume slider). */
export function MenuSection({ label, children }: { label?: string; children?: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="px-2 py-1.5">
      {label && <p className="mb-1 text-[11px] font-semibold tracking-wide text-faint uppercase">{label}</p>}
      {children}
    </div>
  )
}
