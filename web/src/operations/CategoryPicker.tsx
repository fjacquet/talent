// The categories as coloured discs, the usual ones at hand, all of them behind « Autres ».
import { Ellipsis } from 'lucide-react'
import { useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import type { Category } from '../api/queries'
import type { Direction } from '../lib/amountInput'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Disc } from '../ui/Disc'

const atHand = 7

export const belongs = (category: Category, direction: Direction) => category.sense === 'both' || category.sense === direction

const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

/** `ordered` puts the most used first. */
export function CategoryPicker({
  ordered,
  direction,
  value,
  onChange,
}: {
  ordered: Category[]
  direction: Direction
  value: string | null
  onChange: (id: string | null) => void
}) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  const shown = ordered.filter((c) => belongs(c, direction)).slice(0, atHand)
  const picked = ordered.find((c) => c.id === value)
  if (picked && !shown.includes(picked)) shown.splice(atHand - 1, 1, picked)
  return (
    <fieldset className="category">
      <legend>{t('category')}</legend>
      <div className="cats">
        {shown.map((c) => (
          <label key={c.id}>
            <input type="radio" name="category" checked={c.id === value} onChange={() => onChange(c.id)} />
            <span>
              <Disc name={c.name} icon={c.icon} color={c.color} />
              <span className="cat-name">{c.name}</span>
            </span>
          </label>
        ))}
        <button type="button" className="more-cats" onClick={() => setAll(true)}>
          <span className="disc" aria-hidden="true">
            <Ellipsis />
          </span>
          <span className="cat-name">{t('others')}</span>
        </button>
      </div>
      {/* A credit in a category of expense: said, since it does not count as income. */}
      {picked && direction === 'income' && picked.sense === 'expense' && <p className="hint">{t('refundHint', { category: picked.name })}</p>}
      {all &&
        // Outside the form: Enter in the search must not send it.
        createPortal(
          <AllCategories
            ordered={ordered}
            direction={direction}
            onPick={(id) => {
              onChange(id)
              setAll(false)
            }}
            onClose={() => setAll(false)}
          />,
          document.body,
        )}
    </fieldset>
  )
}

/** Each main category followed by its own. */
export function tree(categories: Category[]) {
  const byName = [...categories].sort((a, b) => a.name.localeCompare(b.name))
  return byName.filter((c) => !c.parent_id).flatMap((mother) => [mother, ...byName.filter((c) => c.parent_id === mother.id)])
}

function AllCategories({
  ordered,
  direction,
  onPick,
  onClose,
}: {
  ordered: Category[]
  direction: Direction
  onPick: (id: string | null) => void
  onClose: () => void
}) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const found = tree(ordered).filter((c) => plain(c.name).includes(plain(search.trim())))
  const own = found.filter((c) => belongs(c, direction))
  const refundable = direction === 'income' ? found.filter((c) => c.sense === 'expense') : []
  const list = (categories: Category[]) => (
    <ul className="list">
      {categories.map((c) => (
        <li key={c.id}>
          <button type="button" className={c.parent_id ? 'link-row child' : 'link-row'} onClick={() => onPick(c.id)}>
            <Disc name={c.name} icon={c.icon} color={c.color} />
            <span>{c.name}</span>
          </button>
        </li>
      ))}
    </ul>
  )
  return (
    <Dialog title={t('categories')} onClose={onClose}>
      <label className="field">
        <span>{t('search')}</span>
        <input
          type="search"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          onKeyDown={(event) => {
            const first = own[0] ?? refundable[0]
            if (event.key !== 'Enter' || !first) return
            // Else the key goes on to the button that gets the focus back, and opens the list again.
            event.preventDefault()
            onPick(first.id)
          }}
        />
      </label>
      {!search && (
        <button type="button" className="link-row" onClick={() => onPick(null)}>
          <Disc name="" icon="tag" />
          <span>{t('noCategory')}</span>
        </button>
      )}
      {list(own)}
      {refundable.length > 0 && (
        <>
          <h3>{t('refundOf')}</h3>
          {list(refundable)}
        </>
      )}
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
