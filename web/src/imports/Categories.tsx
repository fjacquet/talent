// The categories a history names, and what each becomes: an existing one, a new one, or none.
import { useTranslation } from 'react-i18next'
import { tree } from '../operations/CategoryPicker'
import { Card } from '../ui/Card'
import type { Preview } from './model'
import type { Books } from './Rows'
import { Select } from './Select'

type Named = NonNullable<Preview['categories']>[number]
type Said = { name: string; category_id?: string | null }

export function Categories({ categories, books, choose }: { categories: Named[]; books: Books; choose: (said: Said[]) => Promise<void> }) {
  const { t } = useTranslation()
  const existing = tree([...books.categories.values()])
  const made = categories.filter((c) => c.new).length
  return (
    <Card>
      {made > 0 && <p className="hint">{t('importCategoriesShared')}</p>}
      <details>
        <summary>
          {t('importCategories', { count: categories.length })}
          {made > 0 && ` · ${t('importCategoriesNew', { count: made })}`}
        </summary>
        {categories.map((c) => (
          <Select
            key={c.name}
            label={c.name}
            value={c.new ? 'new' : (c.category_id ?? '')}
            onChange={(event) => {
              const value = event.target.value
              // Absent is a new one, null is none.
              void choose([{ name: c.name, ...(value !== 'new' && { category_id: value || null }) }]).catch(() => {})
            }}
          >
            {!existing.some((x) => x.name.localeCompare(c.name, undefined, { sensitivity: 'base' }) === 0) && (
              <option value="new">{t('importCategoryNew', { name: c.name })}</option>
            )}
            <option value="">{t('noCategory')}</option>
            {existing.map((x) => (
              <option key={x.id} value={x.id}>
                {x.parent_id ? `\u2003${x.name}` : x.name}
              </option>
            ))}
          </Select>
        ))}
      </details>
    </Card>
  )
}
