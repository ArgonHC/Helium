// Frame of the panels beside a conversation (search, pins, media, threads).

import type { ReactNode } from 'react'
import { IconButton } from '../../components/ui'

export interface SidePanelProps {
  title: string
  closeLabel: string
  onClose: () => void
  /** Wider panels hold full messages (threads). */
  wide?: boolean
  /** Width classes replacing the default ones (e.g. the game table). */
  widthClass?: string
  children: ReactNode
}

export function SidePanel({ title, closeLabel, onClose, wide = false, widthClass, children }: SidePanelProps) {
  return (
    <aside aria-label={title} className={`flex w-full shrink-0 flex-col border-l border-border bg-surface ${widthClass ?? (wide ? 'md:w-96' : 'md:w-80')}`}>
      <header className="flex h-12 shrink-0 items-center justify-between border-b border-border px-3">
        <h2 className="truncate font-semibold">{title}</h2>
        <IconButton icon="close" size="sm" label={closeLabel} onClick={onClose} />
      </header>
      {children}
    </aside>
  )
}
