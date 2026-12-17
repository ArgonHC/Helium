// Overview of the keyboard shortcuts (Ctrl+/), opened from the server menu,
// the home page and the shortcut itself.

import { useTranslation } from 'react-i18next'
import { SHORTCUTS } from '../../app/shortcuts'
import { bindingLabel, parseBinding } from '../../audio/ptt'
import { Dialog } from '../../components/Dialog'
import { Kbd, KeyCombo } from '../../components/Kbd'
import { usePrefs } from '../../stores/prefs'

export function ShortcutsDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const ptt = usePrefs((s) => (s.synced.inputMode === 'ptt' ? parseBinding(s.synced.pttKey) : null))
  return (
    <Dialog title={t('shortcuts.title')} description={t('shortcuts.hint')} onClose={onClose}>
      <dl className="flex flex-col divide-y divide-border">
        {SHORTCUTS.map((s) => (
          <div key={s.id} className="flex items-center justify-between gap-4 py-2.5 text-sm">
            <dt>{t(`shortcuts.actions.${s.id}`)}</dt>
            <dd className="shrink-0">
              <KeyCombo keys={s.keys} />
            </dd>
          </div>
        ))}
        {ptt && (
          <div className="flex items-center justify-between gap-4 py-2.5 text-sm">
            <dt>{t('shortcuts.actions.pushToTalk')}</dt>
            <dd className="shrink-0">
              <Kbd>{bindingLabel(ptt)}</Kbd>
            </dd>
          </div>
        )}
      </dl>
    </Dialog>
  )
}
