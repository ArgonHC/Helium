// Basic UI building blocks shared by the auth pages and the app shell.

import { forwardRef, useId, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode } from 'react'
import { Icon, type IconName } from './icons'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'

const VARIANTS: Record<Variant, string> = {
  primary: 'bg-accent text-white hover:bg-accent-strong disabled:bg-accent/50',
  secondary: 'bg-surface-3 text-text hover:bg-border disabled:opacity-50',
  ghost: 'bg-transparent text-muted hover:bg-surface-3 hover:text-text disabled:opacity-50',
  danger: 'bg-danger text-white hover:brightness-110 disabled:opacity-50',
}

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: Variant
  busy?: boolean
  block?: boolean
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'primary', busy = false, block = false, className = '', children, disabled, type = 'button', ...rest },
  ref,
) {
  return (
    <button
      ref={ref}
      type={type}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
      className={`inline-flex items-center justify-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors disabled:cursor-not-allowed ${VARIANTS[variant]} ${block ? 'w-full' : ''} ${className}`}
      {...rest}
    >
      {busy && <Spinner small />}
      {children}
    </button>
  )
})

export interface FieldProps extends InputHTMLAttributes<HTMLInputElement> {
  label: string
  hint?: ReactNode
  error?: string | null
}

export const TextField = forwardRef<HTMLInputElement, FieldProps>(function TextField(
  { label, hint, error, className = '', id, ...rest },
  ref,
) {
  const generated = useId()
  const inputId = id ?? generated
  const hintId = `${inputId}-hint`
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <label htmlFor={inputId} className="text-xs font-semibold uppercase tracking-wide text-muted">
        {label}
      </label>
      <input
        ref={ref}
        id={inputId}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? hintId : undefined}
        className={`rounded-md border bg-surface-2 px-3 py-2 text-sm text-text placeholder:text-faint focus:border-accent focus:outline-none ${error ? 'border-danger' : 'border-border'}`}
        {...rest}
      />
      {(error || hint) && (
        <p id={hintId} className={`text-xs ${error ? 'text-danger' : 'text-muted'}`}>
          {error || hint}
        </p>
      )}
    </div>
  )
})

export function Spinner({ small = false, label }: { small?: boolean; label?: string }) {
  return (
    <span role={label ? 'status' : undefined} className="inline-flex items-center gap-2">
      <span
        aria-hidden="true"
        className={`inline-block animate-spin rounded-full border-2 border-current border-t-transparent ${small ? 'h-3.5 w-3.5' : 'h-6 w-6'}`}
      />
      {label && <span className="sr-only">{label}</span>}
    </span>
  )
}

export function Alert({ tone = 'error', children }: { tone?: 'error' | 'info' | 'success' | 'warning'; children: ReactNode }) {
  const tones = {
    error: 'border-danger/40 bg-danger/10 text-danger',
    info: 'border-accent/40 bg-accent/10 text-text',
    success: 'border-success/40 bg-success/10 text-success',
    warning: 'border-warning/40 bg-warning/10 text-warning',
  }
  return (
    <div role={tone === 'error' ? 'alert' : 'status'} className={`rounded-md border px-3 py-2 text-sm ${tones[tone]}`}>
      {children}
    </div>
  )
}

export function Logo({ size = 32 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden="true" focusable="false">
      <defs>
        <linearGradient id="helium-logo" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#7aa2ff" />
          <stop offset="1" stopColor="#4374f0" />
        </linearGradient>
      </defs>
      <circle cx="32" cy="32" r="30" fill="url(#helium-logo)" />
      <path d="M22 18v28M42 18v28M22 32h20" stroke="#fff" strokeWidth="6" strokeLinecap="round" fill="none" />
    </svg>
  )
}

export function Avatar({ name, url, size = 32, speaking = false }: { name: string; url?: string | null; size?: number; speaking?: boolean }) {
  const initials = name.trim().slice(0, 2).toUpperCase() || '?'
  let hue = 0
  for (let i = 0; i < name.length; i++) hue = (hue * 31 + name.charCodeAt(i)) % 360
  return (
    <span
      className={`relative inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full text-xs font-semibold text-white ring-2 transition-shadow ${speaking ? 'ring-speaking' : 'ring-transparent'}`}
      style={{ width: size, height: size, background: url ? undefined : `hsl(${hue} 45% 42%)` }}
    >
      {url ? <img src={url} alt="" className="h-full w-full object-cover" draggable={false} /> : initials}
    </span>
  )
}

export interface IconButtonProps extends Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children'> {
  icon: IconName
  /** Accessible name; also shown as tooltip. */
  label: string
  size?: 'sm' | 'md' | 'lg'
  tone?: 'default' | 'active' | 'danger' | 'success'
  /** Toggle buttons expose their state through aria-pressed. */
  pressed?: boolean
}

const ICON_SIZES = { sm: { box: 'h-7 w-7', icon: 16 }, md: { box: 'h-9 w-9', icon: 18 }, lg: { box: 'h-11 w-11', icon: 20 } }
const ICON_TONES = {
  default: 'text-muted hover:bg-surface-3 hover:text-text',
  active: 'bg-surface-3 text-text hover:bg-border',
  danger: 'bg-danger/15 text-danger hover:bg-danger/25',
  success: 'bg-success/15 text-success hover:bg-success/25',
}

/** Square button with an icon; the label is the accessible name. */
export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { icon, label, size = 'md', tone = 'default', pressed, className = '', type = 'button', title, ...rest },
  ref,
) {
  const s = ICON_SIZES[size]
  return (
    <button
      ref={ref}
      type={type}
      aria-label={label}
      title={title ?? label}
      aria-pressed={pressed}
      className={`inline-flex shrink-0 items-center justify-center rounded-md transition-colors disabled:cursor-not-allowed disabled:opacity-40 ${s.box} ${ICON_TONES[tone]} ${className}`}
      {...rest}
    >
      <Icon name={icon} size={s.icon} />
    </button>
  )
})

/** Counter pill, e.g. for unread mentions. */
export function Badge({ count, tone = 'danger', label }: { count: number; tone?: 'danger' | 'accent' | 'muted'; label?: string }) {
  const tones = { danger: 'bg-danger text-white', accent: 'bg-accent text-white', muted: 'bg-surface-3 text-muted' }
  return (
    <span aria-label={label} className={`inline-flex min-w-4 justify-center rounded-full px-1.5 text-[10px] leading-4 font-bold ${tones[tone]}`}>
      {count > 99 ? '99+' : count}
    </span>
  )
}

/** Small label, e.g. a role or a status. */
export function Tag({ children, tone = 'muted', color }: { children: ReactNode; tone?: 'muted' | 'accent' | 'success' | 'warning' | 'danger'; color?: string | null }) {
  const tones = {
    muted: 'border-border text-muted',
    accent: 'border-accent/40 text-accent',
    success: 'border-success/40 text-success',
    warning: 'border-warning/40 text-warning',
    danger: 'border-danger/40 text-danger',
  }
  return (
    <span className={`inline-flex items-center gap-1 rounded border px-1.5 py-px text-[11px] leading-4 font-medium whitespace-nowrap ${tones[tone]}`}>
      {color && <span aria-hidden="true" className="h-2 w-2 rounded-full" style={{ background: color }} />}
      {children}
    </span>
  )
}

/** Keyboard key, e.g. a push-to-talk binding. */
export function Kbd({ children }: { children: ReactNode }) {
  return <kbd className="rounded border border-border bg-surface-3 px-1.5 py-0.5 font-mono text-xs">{children}</kbd>
}

/** Placeholder for empty lists. */
export function EmptyState({ icon, title, children }: { icon?: IconName; title: string; children?: ReactNode }) {
  return (
    <div className="flex flex-col items-center gap-2 px-6 py-10 text-center text-muted">
      {icon && <Icon name={icon} size={32} className="text-faint" />}
      <p className="font-medium text-text">{title}</p>
      {children && <div className="max-w-md text-sm">{children}</div>}
    </div>
  )
}

