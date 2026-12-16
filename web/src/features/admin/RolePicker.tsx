// Checkbox list of roles, highest first, with the role color.

import { useTranslation } from 'react-i18next'
import type { AdminRole } from '../../api/admin'
import { Checkbox } from '../../components/form'
import { roleColor } from '../../lib/format'

export function RolePicker({ roles, value, onChange, label }: { roles: AdminRole[]; value: string[]; onChange: (ids: string[]) => void; label: string }) {
  const { t } = useTranslation()
  const sorted = [...roles].sort((a, b) => b.position - a.position)
  const toggle = (id: string, on: boolean) => onChange(on ? [...value, id] : value.filter((x) => x !== id))
  return (
    <fieldset className="flex flex-col gap-2">
      <legend className="mb-1 text-xs font-semibold tracking-wide text-muted uppercase">{label}</legend>
      {sorted.map((r) => {
        const color = roleColor(r.color)
        return (
          <Checkbox
            key={r.id}
            checked={value.includes(r.id)}
            onChange={(on) => toggle(r.id, on)}
            label={
              <span className="inline-flex items-center gap-2">
                <span aria-hidden="true" className="h-2.5 w-2.5 rounded-full bg-faint" style={color ? { background: color } : undefined} />
                {r.name}
                {r.system_key && <span className="text-xs text-muted">({t('admin.roles.system')})</span>}
              </span>
            }
            description={r.description ?? undefined}
          />
        )
      })}
    </fieldset>
  )
}
