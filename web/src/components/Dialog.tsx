// Modal dialogs. Dialogs are rendered into document.body; while one is open
// the app (#root) and every lower dialog are inert, which keeps keyboard
// focus inside the topmost dialog. Escape and a click on the backdrop close
// it, and focus returns to the element that opened it.

import { useEffect, useId, useRef, useState, useSyncExternalStore, type FormEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../i18n'
import { Alert, Button, IconButton } from './ui'

let stack: string[] = []
const subscribers = new Set<() => void>()

function setStack(next: string[]): void {
  stack = next
  const root = typeof document !== 'undefined' ? document.getElementById('root') : null
  if (root) root.inert = next.length > 0
  for (const fn of subscribers) fn()
}

function subscribe(fn: () => void): () => void {
  subscribers.add(fn)
  return () => subscribers.delete(fn)
}

// A dialog that is not on the stack yet is being opened and will be the top
// one. Treating it as top keeps its panel focusable for the autofocus effect,
// which runs before the stack update re-renders it.
function useIsTopDialog(id: string): boolean {
  return useSyncExternalStore(
    subscribe,
    () => !stack.includes(id) || stack[stack.length - 1] === id,
    () => true,
  )
}

const FOCUSABLE =
  'a[href], button:not([disabled]), input:not([disabled]):not([type="hidden"]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

const SIZES = {
  sm: 'max-w-sm',
  md: 'max-w-lg',
  lg: 'max-w-2xl',
  xl: 'max-w-4xl',
  full: 'max-w-6xl h-[calc(100dvh-2rem)]',
}

export interface DialogProps {
  title: string
  description?: ReactNode
  onClose: () => void
  children: ReactNode
  footer?: ReactNode
  size?: keyof typeof SIZES
  /** Hide the visible title (it stays the accessible name). */
  hideTitle?: boolean
  /** Removes the padding of the body (for custom layouts). */
  flush?: boolean
  /** When false, Escape and backdrop clicks do not close the dialog. */
  dismissible?: boolean
}

export function Dialog({ title, description, onClose, children, footer, size = 'md', hideTitle = false, flush = false, dismissible = true }: DialogProps) {
  const { t } = useTranslation()
  const id = useId()
  const panelRef = useRef<HTMLDivElement>(null)
  const pointerDownOnBackdrop = useRef(false)
  // Captured before the dialog renders, so autoFocus does not overwrite it.
  const [opener] = useState<Element | null>(() => (typeof document !== 'undefined' ? document.activeElement : null))
  const isTop = useIsTopDialog(id)

  useEffect(() => {
    setStack([...stack, id])
    return () => setStack(stack.filter((x) => x !== id))
  }, [id])

  useEffect(() => {
    const panel = panelRef.current
    if (panel && !panel.contains(document.activeElement)) {
      const target = panel.querySelector<HTMLElement>('[data-autofocus]') ?? panel.querySelector<HTMLElement>(FOCUSABLE) ?? panel
      target.focus()
    }
    return () => {
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus()
    }
  }, [opener])

  const close = () => {
    if (dismissible) onClose()
  }

  return createPortal(
    <div
      className="fixed inset-0 z-40 flex items-center justify-center bg-black/60 p-4"
      inert={!isTop}
      onMouseDown={(e) => {
        pointerDownOnBackdrop.current = e.target === e.currentTarget
      }}
      onClick={(e) => {
        if (pointerDownOnBackdrop.current && e.target === e.currentTarget) close()
        pointerDownOnBackdrop.current = false
      }}
    >
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={description ? `${id}-desc` : undefined}
        tabIndex={-1}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && !e.defaultPrevented) {
            e.stopPropagation()
            close()
          }
        }}
        className={`flex max-h-[calc(100dvh-2rem)] w-full flex-col overflow-hidden rounded-xl border border-border bg-surface shadow-2xl focus:outline-none ${SIZES[size]}`}
      >
        <header className={`flex items-start justify-between gap-3 px-5 pt-4 ${hideTitle ? 'sr-only' : ''}`}>
          <div className="min-w-0">
            <h2 id={`${id}-title`} className="text-lg font-semibold">
              {title}
            </h2>
            {description && (
              <div id={`${id}-desc`} className="mt-1 text-sm text-muted">
                {description}
              </div>
            )}
          </div>
          {dismissible && <IconButton icon="close" label={t('ui.close')} size="sm" onClick={onClose} />}
        </header>
        <div className={`min-h-0 flex-1 overflow-y-auto ${flush ? '' : 'px-5 py-4'}`}>{children}</div>
        {footer && <footer className="flex flex-wrap justify-end gap-2 border-t border-border bg-surface-2 px-5 py-3">{footer}</footer>}
      </div>
    </div>,
    document.body,
  )
}

export interface ConfirmDialogProps {
  title: string
  message: ReactNode
  confirmLabel: string
  tone?: 'danger' | 'primary'
  onConfirm: () => Promise<unknown> | void
  onClose: () => void
  children?: ReactNode
  /** Disables the confirm button (e.g. until a form inside is valid). */
  disabled?: boolean
}

/** Asks for confirmation; shows API errors and closes on success. */
export function ConfirmDialog({ title, message, confirmLabel, tone = 'danger', onConfirm, onClose, children, disabled = false }: ConfirmDialogProps) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      await onConfirm()
      onClose()
    } catch (err) {
      setError(apiErrorText(err))
      setBusy(false)
    }
  }
  return (
    <Dialog title={title} onClose={onClose} size="sm">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <div className="text-sm text-muted">{message}</div>
        {children}
        {error && <Alert>{error}</Alert>}
        <div className="flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            {t('app.cancel')}
          </Button>
          <Button type="submit" variant={tone} busy={busy} disabled={disabled} data-autofocus>
            {confirmLabel}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
