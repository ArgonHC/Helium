// Push-to-talk key handling for the focused tab. Bindings are keyboard keys
// (KeyboardEvent.code) or mouse buttons. Global hotkeys outside the browser
// come from the optional local companion (companion.ts).

export type PttBinding = { type: 'key'; code: string } | { type: 'mouse'; button: number }

export function serializeBinding(b: PttBinding): string {
  return b.type === 'key' ? `key:${b.code}` : `mouse:${b.button}`
}

export function parseBinding(value: string | null | undefined): PttBinding | null {
  if (!value) return null
  const [type, rest] = value.split(':', 2)
  if (type === 'key' && rest && /^[A-Za-z0-9]+$/.test(rest)) return { type: 'key', code: rest }
  if (type === 'mouse' && rest && /^[0-9]$/.test(rest)) return { type: 'mouse', button: Number(rest) }
  return null
}

/** Human readable label, e.g. "V", "F13", "Mouse 4". */
export function bindingLabel(b: PttBinding | null): string {
  if (!b) return '–'
  if (b.type === 'mouse') return `Mouse ${b.button + 1}`
  const code = b.code
  if (code.startsWith('Key')) return code.slice(3)
  if (code.startsWith('Digit')) return code.slice(5)
  if (code.startsWith('Numpad')) return `Num ${code.slice(6)}`
  return code.replace(/(Left|Right)$/, ' $1')
}

/** Keys that type text: ignored while an input field has focus. */
export function isTypingKey(code: string): boolean {
  return /^(Key[A-Z]|Digit[0-9]|Space|Minus|Equal|Bracket(Left|Right)|Backslash|Semicolon|Quote|Comma|Period|Slash|Backquote|IntlBackslash|Enter|Backspace|Tab)$/.test(
    code,
  )
}

function isEditable(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  const tag = target.tagName
  if (tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (tag === 'INPUT') {
    const type = (target as HTMLInputElement).type
    return !['checkbox', 'radio', 'button', 'submit', 'range', 'color', 'file'].includes(type)
  }
  return false
}

export class PushToTalk {
  private binding: PttBinding | null = null
  private releaseDelay = 200
  private localDown = false
  private externalDown = false
  private active = false
  private releaseTimer: ReturnType<typeof setTimeout> | undefined
  private detach: (() => void) | null = null
  private readonly onChange: (active: boolean) => void

  constructor(onChange: (active: boolean) => void) {
    this.onChange = onChange
  }

  configure(binding: PttBinding | null, releaseDelayMs: number): void {
    this.binding = binding
    this.releaseDelay = Math.min(2000, Math.max(0, releaseDelayMs))
    if (!binding) this.setLocal(false)
  }

  get isActive(): boolean {
    return this.active
  }

  attach(target: Window = window): void {
    if (this.detach) return
    const keydown = (ev: KeyboardEvent) => {
      const b = this.binding
      if (!b || b.type !== 'key' || ev.code !== b.code || ev.repeat) return
      if (isEditable(ev.target) && isTypingKey(ev.code)) return
      this.setLocal(true)
    }
    const keyup = (ev: KeyboardEvent) => {
      const b = this.binding
      if (b?.type === 'key' && ev.code === b.code) this.setLocal(false)
    }
    const mousedown = (ev: MouseEvent) => {
      const b = this.binding
      if (b?.type === 'mouse' && ev.button === b.button) {
        if (b.button > 2) ev.preventDefault()
        this.setLocal(true)
      }
    }
    const mouseup = (ev: MouseEvent) => {
      const b = this.binding
      if (b?.type === 'mouse' && ev.button === b.button) this.setLocal(false)
    }
    // Key-up events are lost when the window loses focus.
    const blur = () => this.setLocal(false)
    target.addEventListener('keydown', keydown, true)
    target.addEventListener('keyup', keyup, true)
    target.addEventListener('mousedown', mousedown, true)
    target.addEventListener('mouseup', mouseup, true)
    target.addEventListener('blur', blur)
    this.detach = () => {
      target.removeEventListener('keydown', keydown, true)
      target.removeEventListener('keyup', keyup, true)
      target.removeEventListener('mousedown', mousedown, true)
      target.removeEventListener('mouseup', mouseup, true)
      target.removeEventListener('blur', blur)
    }
  }

  dispose(): void {
    this.detach?.()
    this.detach = null
    clearTimeout(this.releaseTimer)
    this.localDown = false
    this.externalDown = false
    this.update(false, true)
  }

  /** Push-to-talk state reported by the companion (global hotkey). */
  setExternal(down: boolean): void {
    this.externalDown = down
    this.evaluate()
  }

  private setLocal(down: boolean): void {
    this.localDown = down
    this.evaluate()
  }

  private evaluate(): void {
    const down = this.localDown || this.externalDown
    if (down) {
      clearTimeout(this.releaseTimer)
      this.releaseTimer = undefined
      this.update(true)
    } else if (this.active && this.releaseTimer === undefined) {
      this.releaseTimer = setTimeout(() => {
        this.releaseTimer = undefined
        if (!this.localDown && !this.externalDown) this.update(false)
      }, this.releaseDelay)
    }
  }

  private update(active: boolean, silent = false): void {
    if (this.active === active) return
    this.active = active
    if (!silent) this.onChange(active)
  }
}
