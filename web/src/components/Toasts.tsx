// Toasts render into document.body so they stay usable while a dialog makes
// the app (#root) inert.

import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { useToasts } from '../stores/toasts'

const TONES = {
  info: 'border-border bg-surface-2',
  success: 'border-success/50 bg-surface-2',
  warning: 'border-warning/50 bg-surface-2',
  error: 'border-danger/50 bg-surface-2',
}

export function Toasts() {
  const { t } = useTranslation()
  const toasts = useToasts((s) => s.toasts)
  const dismiss = useToasts((s) => s.dismiss)
  return createPortal(
    <div aria-live="polite" className="pointer-events-none fixed right-[calc(1rem+env(safe-area-inset-right))] bottom-[calc(1rem+env(safe-area-inset-bottom))] z-[60] flex w-80 max-w-[calc(100vw-2rem)] flex-col gap-2">
      {toasts.map((toast) => (
        <div
          key={toast.id}
          role={toast.tone === 'error' ? 'alert' : 'status'}
          className={`pointer-events-auto flex items-start gap-3 rounded-lg border px-3 py-2 text-sm shadow-lg ${TONES[toast.tone]}`}
        >
          <p className="flex-1">{t(toast.message, toast.values ?? {})}</p>
          {toast.action && (
            <button
              type="button"
              className="font-medium text-accent hover:underline"
              onClick={() => {
                toast.action?.run()
                dismiss(toast.id)
              }}
            >
              {t(toast.action.label)}
            </button>
          )}
          <button type="button" className="text-muted hover:text-text" aria-label={t('app.dismiss')} onClick={() => dismiss(toast.id)}>
            ×
          </button>
        </div>
      ))}
    </div>,
    document.body,
  )
}
