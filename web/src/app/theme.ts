// Applies the color theme chosen on this device. Without a choice the
// stylesheet follows the system setting (prefers-color-scheme).

import { usePrefs, type Theme } from '../stores/prefs'

function apply(theme: Theme): void {
  const root = document.documentElement
  if (theme === 'system') delete root.dataset.theme
  else root.dataset.theme = theme
}

apply(usePrefs.getState().device.theme)
usePrefs.subscribe((state, prev) => {
  if (state.device.theme !== prev.device.theme) apply(state.device.theme)
})
