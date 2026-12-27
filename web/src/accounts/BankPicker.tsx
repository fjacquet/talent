// The bank chosen by name, when there is no IBAN to read it from.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Field } from '../ui/Field'
import type { Bank } from './iban'

const shown = 50
// Without case or accents: "societe" finds "Société".
const plain = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()

export function BankPicker({ banks, onPick, onClose }: { banks: Bank[]; onPick: (bank: Bank) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')
  const found = banks.filter((bank) => plain(bank.name).includes(plain(search.trim())))
  return (
    <Dialog title={t('chooseBankTitle')} onClose={onClose}>
      <Field label={t('searchBank')} type="search" value={search} onChange={setSearch} autoComplete="off" autoFocus />
      <ul className="card rows banks">
        {found.slice(0, shown).map((bank) => (
          <li key={`${bank.country} ${bank.codes[0] ?? bank.name}`}>
            <button type="button" className="row" onClick={() => onPick(bank)}>
              <span>{bank.name}</span>
              <small>{bank.country}</small>
            </button>
          </li>
        ))}
      </ul>
      <p role="status" className="hint">
        {found.length === 0 ? t('bankNone') : found.length > shown && t('bankMore')}
      </p>
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
