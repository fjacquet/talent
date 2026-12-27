import { useTranslation } from 'react-i18next'
import type { Category } from '../api/queries'

export function CategorySelect({ label, categories, value, onChange }: { label: string; categories: Category[]; value: string; onChange: (id: string) => void }) {
  const { t } = useTranslation()
  const mother = (c: Category) => categories.find((m) => m.id === c.parent_id)?.name
  const named = categories
    .map((c) => ({ id: c.id, name: [mother(c), c.name].filter(Boolean).join(' · ') }))
    .sort((a, b) => a.name.localeCompare(b.name))
  return (
    <label className="field">
      <span>{label}</span>
      <select value={value} onChange={(event) => onChange(event.target.value)}>
        <option value="">{t('noCategory')}</option>
        {named.map((c) => (
          <option key={c.id} value={c.id}>
            {c.name}
          </option>
        ))}
      </select>
    </label>
  )
}
