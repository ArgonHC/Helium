// Translates the keys chosen in Helium (KeyboardEvent.code) to the trigger
// format of the GlobalShortcuts portal, as a suggestion for the system's
// dialog: https://specifications.freedesktop.org/shortcuts-spec/latest/
//
// The system takes a global key away from all other programs. Keys that type
// text, modifiers and mouse buttons are therefore not suggested; the user
// picks a key or combination in the dialog instead.
'use strict'

const KEYS = {
  Pause: 'Pause',
  ScrollLock: 'Scroll_Lock',
  PrintScreen: 'Print',
  Insert: 'Insert',
  Home: 'Home',
  End: 'End',
  PageUp: 'Page_Up',
  PageDown: 'Page_Down',
  ContextMenu: 'Menu',
}

/** @param {{ kind: string, code?: string } | null | undefined} binding */
function preferredTrigger(binding) {
  if (!binding || binding.kind !== 'key' || typeof binding.code !== 'string') return null
  if (/^F([1-9]|1[0-9]|2[0-4])$/.test(binding.code)) return binding.code
  return Object.hasOwn(KEYS, binding.code) ? KEYS[binding.code] : null
}

module.exports = { preferredTrigger }
