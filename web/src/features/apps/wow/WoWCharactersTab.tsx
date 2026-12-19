// Settings tab of WoW Forever: link characters by armory link or name,
// choose the main, refresh and remove them.

import { useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { addWoWCharacter, refreshWoWCharacter, removeWoWCharacter, setWoWMain, type WoWCharacter } from '../../../api/apps'
import { isApiError } from '../../../api/errors'
import { ConfirmDialog } from '../../../components/Dialog'
import { Section, SelectField } from '../../../components/form'
import { Alert, Button, IconButton, Spinner, TextField } from '../../../components/ui'
import { apiErrorText } from '../../../i18n'
import { useRealtime } from '../../../stores/realtime'
import { toast } from '../../../stores/toasts'
import { looksLikeCharacter, WOW_REGIONS } from './settings'
import { applyWoWCharacters, useWoWCharacters, useWoWSettings } from './store'
import { CharacterCard } from './WoW'

function errorText(err: unknown, t: (key: string) => string): string {
  if (isApiError(err, 'validation_failed') && (err.field === 'character' || err.field === 'region')) return t(`apps.wow.errors.${err.field}`)
  return apiErrorText(err)
}

export function WoWCharactersTab() {
  const { t } = useTranslation()
  const settings = useWoWSettings()
  const selfId = useRealtime((s) => s.selfId) ?? undefined
  const query = useWoWCharacters(selfId, !!settings)
  const qc = useQueryClient()
  const [input, setInput] = useState('')
  const [region, setRegion] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [working, setWorking] = useState<string | null>(null)
  const [removing, setRemoving] = useState<WoWCharacter | null>(null)

  if (!settings) return null
  const list = query.data ?? []
  const full = list.length >= settings.max_characters
  const isLink = /:\/\/|armory/i.test(input)

  /** Applies a change locally until the event arrives. */
  const changed = (main: WoWCharacter | null | undefined) => {
    if (!selfId) return
    applyWoWCharacters(
      selfId,
      main ? { id: main.id, name: main.name, surname: main.surname, level: main.level, class: main.class, faction: main.faction.type } : null,
    )
    void qc.invalidateQueries({ queryKey: ['wow', 'characters', selfId] })
  }

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const c = await addWoWCharacter(input.trim(), region ?? settings.region)
      setInput('')
      toast('apps.wow.added', 'success', { name: `${c.name} ${c.surname}` })
      changed(c.is_main ? c : list.find((x) => x.is_main))
    } catch (err) {
      setError(errorText(err, t))
    } finally {
      setBusy(false)
    }
  }

  const run = async (id: string, fn: () => Promise<void>) => {
    setWorking(id)
    try {
      await fn()
    } catch (err) {
      toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) })
    } finally {
      setWorking(null)
    }
  }

  return (
    <>
      <Section title={t('apps.wow.settings.title')} description={t('apps.wow.settings.description')}>
        {!settings.configured ? (
          <Alert tone="info">{t('apps.wow.settings.notConfigured')}</Alert>
        ) : (
          <form onSubmit={add} className="flex flex-col gap-3">
            <div className="flex flex-wrap items-start gap-3">
              <TextField
                label={t('apps.wow.settings.character')}
                placeholder={t('apps.wow.settings.characterPlaceholder')}
                value={input}
                onChange={(e) => setInput(e.target.value)}
                className="min-w-64 flex-1"
                autoComplete="off"
                spellCheck={false}
                disabled={full}
              />
              {!isLink && (
                <SelectField
                  label={t('apps.wow.settings.region')}
                  value={region ?? settings.region}
                  onChange={(e) => setRegion(e.target.value)}
                  options={WOW_REGIONS.map((r) => ({ value: r, label: t(`apps.wow.regions.${r}`) }))}
                  disabled={full}
                />
              )}
            </div>
            <p className="text-xs text-muted">{t('apps.wow.settings.hint')}</p>
            {error && <Alert>{error}</Alert>}
            <div className="flex flex-wrap items-center gap-3">
              <Button type="submit" disabled={busy || full || !looksLikeCharacter(input)}>
                {busy ? t('apps.wow.settings.adding') : t('apps.wow.settings.add')}
              </Button>
              <span className="text-xs text-muted">{t('apps.wow.settings.count', { count: list.length, max: settings.max_characters })}</span>
            </div>
          </form>
        )}
      </Section>
      <Section title={t('apps.wow.settings.list')}>
        {query.isPending ? (
          <Spinner label={t('apps.wow.loading')} />
        ) : list.length === 0 ? (
          <p className="text-sm text-muted">{t('apps.wow.settings.empty')}</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {list.map((c) => {
              const name = `${c.name} ${c.surname}`
              return (
                <CharacterCard
                  key={c.id}
                  character={c}
                  actions={
                    <>
                      {!c.is_main && (
                        <IconButton
                          icon="star"
                          size="sm"
                          label={t('apps.wow.settings.makeMain', { name })}
                          disabled={working === c.id}
                          onClick={() =>
                            void run(c.id, async () => {
                              await setWoWMain(c.id)
                              changed(c)
                            })
                          }
                        />
                      )}
                      <IconButton
                        icon="refresh"
                        size="sm"
                        label={t('apps.wow.settings.refresh', { name })}
                        disabled={working === c.id || !settings.configured}
                        onClick={() =>
                          void run(c.id, async () => {
                            const updated = await refreshWoWCharacter(c.id)
                            qc.setQueryData<WoWCharacter[]>(['wow', 'characters', selfId], (old) => old?.map((x) => (x.id === c.id ? updated : x)))
                            void qc.invalidateQueries({ queryKey: ['wow', 'characters', selfId] })
                          })
                        }
                      />
                      <IconButton icon="trash" size="sm" label={t('apps.wow.settings.remove', { name })} onClick={() => setRemoving(c)} />
                    </>
                  }
                />
              )
            })}
          </ul>
        )}
      </Section>
      {removing && (
        <ConfirmDialog
          title={t('apps.wow.settings.removeTitle', { name: `${removing.name} ${removing.surname}` })}
          message={t('apps.wow.settings.removeText')}
          confirmLabel={t('apps.wow.settings.removeConfirm')}
          onConfirm={async () => {
            await removeWoWCharacter(removing.id)
            const rest = list.filter((x) => x.id !== removing.id)
            changed(removing.is_main ? rest[0] : list.find((x) => x.is_main))
          }}
          onClose={() => setRemoving(null)}
        />
      )}
    </>
  )
}
