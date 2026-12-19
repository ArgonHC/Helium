// Form controls with labels, hints and accessible state: text areas,
// selects, switches, sliders, checkboxes and a field wrapper.

import {
  forwardRef,
  useId,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
} from 'react'

const LABEL = 'text-xs font-semibold uppercase tracking-wide text-muted'
const INPUT =
  'rounded-md border bg-surface-2 px-3 py-2 text-sm text-text placeholder:text-faint focus:border-accent focus:outline-none disabled:opacity-60'

function Hint({ id, hint, error }: { id: string; hint?: ReactNode; error?: string | null }) {
  if (!hint && !error) return null
  return (
    <p id={id} className={`text-xs ${error ? 'text-danger' : 'text-muted'}`}>
      {error || hint}
    </p>
  )
}

export interface TextAreaProps extends TextareaHTMLAttributes<HTMLTextAreaElement> {
  label: string
  hint?: ReactNode
  error?: string | null
}

export const TextArea = forwardRef<HTMLTextAreaElement, TextAreaProps>(function TextArea(
  { label, hint, error, className = '', id, rows = 3, ...rest },
  ref,
) {
  const generated = useId()
  const inputId = id ?? generated
  const hintId = `${inputId}-hint`
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <label htmlFor={inputId} className={LABEL}>
        {label}
      </label>
      <textarea
        ref={ref}
        id={inputId}
        rows={rows}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? hintId : undefined}
        className={`${INPUT} resize-y ${error ? 'border-danger' : 'border-border'}`}
        {...rest}
      />
      <Hint id={hintId} hint={hint} error={error} />
    </div>
  )
})

export interface SelectFieldProps extends SelectHTMLAttributes<HTMLSelectElement> {
  label: string
  hint?: ReactNode
  error?: string | null
  options: { value: string; label: string; disabled?: boolean }[]
  /** Visually hide the label (it stays the accessible name). */
  hideLabel?: boolean
}

export const SelectField = forwardRef<HTMLSelectElement, SelectFieldProps>(function SelectField(
  { label, hint, error, options, className = '', id, hideLabel = false, ...rest },
  ref,
) {
  const generated = useId()
  const inputId = id ?? generated
  const hintId = `${inputId}-hint`
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <label htmlFor={inputId} className={hideLabel ? 'sr-only' : LABEL}>
        {label}
      </label>
      <select
        ref={ref}
        id={inputId}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? hintId : undefined}
        className={`${INPUT} ${error ? 'border-danger' : 'border-border'}`}
        {...rest}
      >
        {options.map((o) => (
          <option key={o.value} value={o.value} disabled={o.disabled}>
            {o.label}
          </option>
        ))}
      </select>
      <Hint id={hintId} hint={hint} error={error} />
    </div>
  )
})

export interface SwitchProps {
  label: string
  description?: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  className?: string
  /** Keep the label for screen readers only (e.g. in a table row). */
  hideLabel?: boolean
}

/** On/off toggle (role="switch") with a label and optional description. */
export function Switch({ label, description, checked, onChange, disabled = false, className = '', hideLabel = false }: SwitchProps) {
  const id = useId()
  return (
    <div className={`flex items-start justify-between gap-4 ${className}`}>
      <div className={hideLabel ? 'sr-only' : 'min-w-0'}>
        <label htmlFor={id} className="text-sm font-medium">
          {label}
        </label>
        {description && (
          <p id={`${id}-desc`} className="mt-0.5 text-xs text-muted">
            {description}
          </p>
        )}
      </div>
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={checked}
        aria-describedby={description ? `${id}-desc` : undefined}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={`relative mt-0.5 inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${checked ? 'bg-accent' : 'bg-surface-3 ring-1 ring-border'}`}
      >
        <span
          aria-hidden="true"
          className={`inline-block h-4 w-4 rounded-full bg-white shadow transition-transform ${checked ? 'translate-x-4.5' : 'translate-x-0.5'}`}
        />
      </button>
    </div>
  )
}

export interface SliderProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'onChange' | 'value' | 'type'> {
  label: string
  value: number
  onChange: (value: number) => void
  min: number
  max: number
  step?: number
  /** Text shown next to the label, e.g. "120 %". */
  display?: string
  hint?: ReactNode
  hideLabel?: boolean
}

/** Range input with a visible value. */
export function Slider({ label, value, onChange, min, max, step = 1, display, hint, hideLabel = false, className = '', id, ...rest }: SliderProps) {
  const generated = useId()
  const inputId = id ?? generated
  return (
    <div className={`flex flex-col gap-1.5 ${className}`}>
      <div className={`flex items-center justify-between gap-2 ${hideLabel ? 'sr-only' : ''}`}>
        <label htmlFor={inputId} className={LABEL}>
          {label}
        </label>
        <span className="text-xs text-muted tabular-nums">{display ?? value}</span>
      </div>
      <input
        id={inputId}
        type="range"
        min={min}
        max={max}
        step={step}
        value={value}
        aria-valuetext={display}
        aria-describedby={hint ? `${inputId}-hint` : undefined}
        onChange={(e) => onChange(Number(e.target.value))}
        className="h-2 w-full cursor-pointer accent-accent"
        {...rest}
      />
      {hint && (
        <p id={`${inputId}-hint`} className="text-xs text-muted">
          {hint}
        </p>
      )}
    </div>
  )
}

export interface CheckboxProps extends Omit<InputHTMLAttributes<HTMLInputElement>, 'type' | 'onChange'> {
  label: ReactNode
  description?: ReactNode
  onChange: (checked: boolean) => void
}

export function Checkbox({ label, description, onChange, className = '', id, ...rest }: CheckboxProps) {
  const generated = useId()
  const inputId = id ?? generated
  return (
    <div className={`flex items-start gap-2 ${className}`}>
      <input
        id={inputId}
        type="checkbox"
        onChange={(e) => onChange(e.target.checked)}
        aria-describedby={description ? `${inputId}-desc` : undefined}
        className="mt-0.5 h-4 w-4 shrink-0 accent-accent"
        {...rest}
      />
      <div className="min-w-0">
        <label htmlFor={inputId} className="text-sm">
          {label}
        </label>
        {description && (
          <p id={`${inputId}-desc`} className="text-xs text-muted">
            {description}
          </p>
        )}
      </div>
    </div>
  )
}

/** A titled group of settings. */
export function Section({ title, description, children, actions }: { title: string; description?: ReactNode; children: ReactNode; actions?: ReactNode }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="flex flex-col gap-4 rounded-lg border border-border bg-surface p-4">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h3 id={id} className="font-semibold">
            {title}
          </h3>
          {description && <p className="mt-0.5 text-sm text-muted">{description}</p>}
        </div>
        {actions && <div className="flex shrink-0 gap-2">{actions}</div>}
      </div>
      {children}
    </section>
  )
}
