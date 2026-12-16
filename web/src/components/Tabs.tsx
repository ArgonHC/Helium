// Accessible tabs (WAI-ARIA tabs pattern with automatic activation).

import { useId, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { Icon, type IconName } from './icons'

export interface TabItem<T extends string> {
  id: T
  label: string
  icon?: IconName
  hidden?: boolean
}

export interface TabsProps<T extends string> {
  label: string
  tabs: TabItem<T>[]
  value: T
  onChange: (id: T) => void
  orientation?: 'horizontal' | 'vertical'
  children: ReactNode
  className?: string
}

export function Tabs<T extends string>({ label, tabs, value, onChange, orientation = 'horizontal', children, className = '' }: TabsProps<T>) {
  const base = useId()
  const listRef = useRef<HTMLDivElement>(null)
  const visible = tabs.filter((t) => !t.hidden)
  const vertical = orientation === 'vertical'

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const idx = visible.findIndex((t) => t.id === value)
    const prev = vertical ? 'ArrowUp' : 'ArrowLeft'
    const next = vertical ? 'ArrowDown' : 'ArrowRight'
    let target = -1
    if (e.key === next) target = (idx + 1) % visible.length
    else if (e.key === prev) target = (idx - 1 + visible.length) % visible.length
    else if (e.key === 'Home') target = 0
    else if (e.key === 'End') target = visible.length - 1
    if (target < 0) return
    e.preventDefault()
    onChange(visible[target].id)
    listRef.current?.querySelector<HTMLElement>(`#${CSS.escape(`${base}-tab-${visible[target].id}`)}`)?.focus()
  }

  return (
    <div className={`flex min-h-0 ${vertical ? 'flex-col sm:flex-row' : 'flex-col'} ${className}`}>
      <div
        ref={listRef}
        role="tablist"
        aria-label={label}
        aria-orientation={orientation}
        onKeyDown={onKeyDown}
        className={
          vertical
            ? 'flex shrink-0 gap-0.5 overflow-x-auto border-b border-border p-2 sm:w-52 sm:flex-col sm:overflow-y-auto sm:border-r sm:border-b-0'
            : 'flex shrink-0 gap-1 overflow-x-auto border-b border-border'
        }
      >
        {visible.map((t) => {
          const selected = t.id === value
          return (
            <button
              key={t.id}
              id={`${base}-tab-${t.id}`}
              type="button"
              role="tab"
              aria-selected={selected}
              aria-controls={`${base}-panel`}
              tabIndex={selected ? 0 : -1}
              onClick={() => onChange(t.id)}
              className={
                vertical
                  ? `flex items-center gap-2 rounded-md px-3 py-2 text-left text-sm whitespace-nowrap ${selected ? 'bg-surface-3 text-text' : 'text-muted hover:bg-surface-2 hover:text-text'}`
                  : `-mb-px flex items-center gap-2 border-b-2 px-3 py-2 text-sm whitespace-nowrap ${selected ? 'border-accent text-text' : 'border-transparent text-muted hover:text-text'}`
              }
            >
              {t.icon && <Icon name={t.icon} size={16} />}
              {t.label}
            </button>
          )
        })}
      </div>
      <div
        id={`${base}-panel`}
        role="tabpanel"
        aria-labelledby={`${base}-tab-${value}`}
        tabIndex={0}
        className="min-h-0 min-w-0 flex-1 overflow-y-auto focus:outline-none"
      >
        {children}
      </div>
    </div>
  )
}
