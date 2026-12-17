// Quick switcher (Ctrl+K): jump to a channel, a direct message or a person
// by typing part of the name. Arrow keys select, Enter opens.

import { useEffect, useId, useMemo, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router'
import { Permission, hasPermission } from '../../api/permissions'
import { Dialog } from '../../components/Dialog'
import { Icon } from '../../components/icons'
import { Kbd } from '../../components/Kbd'
import { Badge } from '../../components/ui'
import { apiErrorText } from '../../i18n'
import { useRealtime } from '../../stores/realtime'
import { toast } from '../../stores/toasts'
import { useUi } from '../../stores/ui'
import { openDirectMessage } from '../users/actions'
import { UserAvatar } from '../users/UserAvatar'
import { rankItems, switcherItems, type SwitcherItem } from './search'

export function QuickSwitcher({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const listId = useId()
  const channels = useRealtime((s) => s.channels)
  const dms = useRealtime((s) => s.dms)
  const users = useRealtime((s) => s.users)
  const roles = useRealtime((s) => s.roles)
  const readStates = useRealtime((s) => s.readStates)
  const selfId = useRealtime((s) => s.selfId)
  const perms = useRealtime((s) => s.permissions)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const items = useMemo(() => switcherItems({ channels, dms, users, roles, readStates, selfId }), [channels, dms, users, roles, readStates, selfId])
  const results = useMemo(() => rankItems(items, query), [items, query])
  const selected = Math.min(active, Math.max(0, results.length - 1))
  const optionId = (i: number) => `${listId}-${i}`

  useEffect(() => {
    document.getElementById(`${listId}-${selected}`)?.scrollIntoView({ block: 'nearest' })
  }, [selected, listId])

  const choose = (item: SwitcherItem | undefined) => {
    if (!item) return
    onClose()
    if (item.kind === 'channel') navigate(`/channels/${item.id}`)
    else if (item.kind === 'dm') navigate(`/dms/${item.id}`)
    else if (hasPermission(perms, Permission.DirectMessages)) {
      openDirectMessage(item.id)
        .then((id) => navigate(`/dms/${id}`))
        .catch((err: unknown) => toast('ui.errorWithReason', 'error', { reason: apiErrorText(err) }))
    } else {
      useUi.getState().openModal({ kind: 'profile', userId: item.id })
    }
  }

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      if (results.length === 0) return
      setActive((selected + (e.key === 'ArrowDown' ? 1 : results.length - 1)) % results.length)
    } else if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
      e.preventDefault()
      choose(results[selected])
    }
  }

  return (
    <Dialog title={t('switcher.title')} onClose={onClose} hideTitle flush>
      <div className="flex items-center gap-2 border-b border-border px-4">
        <Icon name="search" className="text-faint" />
        <input
          data-autofocus
          type="text"
          role="combobox"
          aria-label={t('switcher.title')}
          aria-expanded={results.length > 0}
          aria-controls={listId}
          aria-activedescendant={results.length > 0 ? optionId(selected) : undefined}
          aria-autocomplete="list"
          autoComplete="off"
          spellCheck={false}
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
            setActive(0)
          }}
          onKeyDown={onKeyDown}
          placeholder={t('switcher.placeholder')}
          className="h-14 min-w-0 flex-1 bg-transparent text-base outline-none placeholder:text-faint"
        />
      </div>
      <ul id={listId} role="listbox" aria-label={t('switcher.results')} className="max-h-[min(60vh,28rem)] overflow-y-auto p-2">
        {results.map((item, i) => (
          <li
            key={item.key}
            id={optionId(i)}
            role="option"
            aria-selected={i === selected}
            onMouseMove={() => i !== selected && setActive(i)}
            onClick={() => choose(item)}
            className={`flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm ${i === selected ? 'bg-surface-3 text-text' : 'text-muted'}`}
          >
            <ItemIcon item={item} />
            <span className={`min-w-0 truncate ${item.unread || item.mentions > 0 ? 'font-semibold text-text' : ''}`}>{item.label}</span>
            <span className="min-w-0 flex-1 truncate text-xs text-faint">
              {item.kind === 'dm' ? t('switcher.directMessage') : item.kind === 'user' ? item.detail : item.detail && t('switcher.inCategory', { name: item.detail })}
            </span>
            {item.mentions > 0 && <Badge count={item.mentions} label={t('channels.mentions', { count: item.mentions })} />}
          </li>
        ))}
        {results.length === 0 && <li className="px-3 py-6 text-center text-sm text-muted">{t('switcher.empty')}</li>}
      </ul>
      <footer className="flex flex-wrap gap-x-4 gap-y-1 border-t border-border bg-surface-2 px-4 py-2 text-xs text-faint">
        <span>
          <Kbd>↑</Kbd> <Kbd>↓</Kbd> {t('switcher.hintSelect')}
        </span>
        <span>
          <Kbd>Enter</Kbd> {t('switcher.hintOpen')}
        </span>
        <span>
          <Kbd>Esc</Kbd> {t('switcher.hintClose')}
        </span>
        <span className="ml-auto">{t('switcher.hintFilter')}</span>
      </footer>
    </Dialog>
  )
}

function ItemIcon({ item }: { item: SwitcherItem }) {
  const user = useRealtime((s) => (item.userId ? s.users[item.userId] : undefined))
  if (item.kind === 'channel') return <Icon name={item.channelKind === 'voice' ? 'volume' : 'hash'} className="text-faint" />
  return <UserAvatar name={item.label} url={user?.avatar_url} size={20} presence={user?.presence} />
}
