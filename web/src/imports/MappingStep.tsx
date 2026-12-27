// A CSV of an unknown layout: each field with its column and an example, and the first rows as they
// will be read.
import { TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { dateText } from '../lib/dateInput'
import { currencies } from '../money/money'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import type { Unknown } from './ImportFlow'
import { dateFormats, mappingReady, readAmount, readDate, readRow, type Mapping } from './model'
import { Select } from './Select'

type Column = 'date' | 'amount' | 'debit' | 'credit' | 'payee' | 'text' | 'currency' | 'category' | 'account' | 'note' | 'ref'

export function MappingStep({ unknown, which, send }: { unknown: Unknown; which?: string; send: (mapping: Mapping) => void }) {
  const { t, i18n } = useTranslation()
  const { header, sample, mapping: guessed } = unknown.needs
  const rows = sample ?? []
  const [m, setMapping] = useState<Mapping>(guessed)
  const change = (part: Partial<Mapping>) => setMapping({ ...m, ...part })
  const [two, setTwo] = useState(!guessed.amount && !!(guessed.debit || guessed.credit))
  const columns = Array.from({ length: header?.length || rows[0]?.length || 0 }, (_, i) => header?.[i] || t('importColumn', { n: i + 1 }))
  const example = (column?: number) => (column ? (rows.find((r) => r[column - 1]?.trim())?.[column - 1] ?? '') : '')
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })

  const column = (name: Column, label: string, none = t('importNoColumn')) => (
    <Select label={label} note={m[name] ? t('importExample', { value: example(m[name]) }) : undefined} value={m[name] ?? 0} onChange={(event) => change({ [name]: Number(event.target.value) })}>
        <option value={0}>{none}</option>
        {columns.map((title, i) => (
          <option key={i} value={i + 1}>
            {title}
          </option>
        ))}
      </Select>
  )

  // Both shown by their effect on the file's own example.
  const dates = dateFormats.filter((f) => f === m.date_format || readDate(example(m.date), f))
  const amountExample = example(two ? m.debit || m.credit : m.amount)
  const first = rows.slice(0, 3).map((cells) => readRow(m, cells))

  return (
    <Page title={t('importColumns')} eyebrow={which}>
      <Link to="/import" className="back">
        {t('cancel')}
      </Link>
      <p>{t('importColumnsText')}</p>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          if (mappingReady(m)) send(m)
        }}
      >
        <Card>
          <label className="check">
            <input type="checkbox" checked={!!m.history} onChange={(event) => change({ history: event.target.checked, ...(event.target.checked && { ref: 0 }) })} />
            {t('importHistory')}
          </label>
          {m.history && <p className="hint">{t('importHistoryHint')}</p>}
          {column('date', t('importDate'))}
          <Select label={t('importDateFormat')} value={m.date_format ?? ''} onChange={(event) => change({ date_format: event.target.value })} required>
              <option value="">{t('importPick')}</option>
              {dates.map((f) => {
                const read = readDate(example(m.date), f)
                const written = f.replace('2006', t('importYyyy')).replace('06', t('importYy')).replace('01', t('importMm')).replace('02', t('importDd'))
                return (
                  <option key={f} value={f}>
                    {read ? `${written} : ${day(read)}` : written}
                  </option>
                )
              })}
            </Select>
          <label className="check">
            <input
              type="checkbox"
              checked={two}
              onChange={(event) => {
                setTwo(event.target.checked)
                change(event.target.checked ? { amount: 0 } : { debit: 0, credit: 0 })
              }}
            />
            {t('importTwoColumns')}
          </label>
          {two ? (
            <>
              {column('debit', t('importDebit'))}
              {column('credit', t('importCredit'))}
            </>
          ) : (
            column('amount', t('amount'))
          )}
          <Select label={t('importDecimal')} value={m.decimal ?? '.'} onChange={(event) => change({ decimal: event.target.value })}>
              {(['.', ','] as const).map((sign) => (
                <option key={sign} value={sign}>
                  {t(sign === '.' ? 'importPoint' : 'importComma', {
                    value: amountExample,
                    read: readAmount(amountExample, sign) ?? t('importUnreadable'),
                  })}
                </option>
              ))}
            </Select>
          {column('payee', t('importPayee'))}
          {column('text', t('importText'))}
          {column('currency', t('currency'), t('importOneCurrency'))}
          {!m.currency && (
            <Select label={t('importCurrency')} value={m.money ?? ''} onChange={(event) => change({ money: event.target.value })} required>
                <option value="">{t('importPick')}</option>
                {currencies.map((c) => (
                  <option key={c}>{c}</option>
                ))}
              </Select>
          )}
          {m.history ? (
            <>
              {column('category', t('category'))}
              {column('account', t('account'))}
              {column('note', t('importNote'))}
              {column('ref', t('importOperationNumber'))}
              <p className="hint">{t('importOperationNumberHint')}</p>
            </>
          ) : (
            <details>
              <summary>{t('importOtherColumns')}</summary>
              {column('category', t('category'))}
              {column('account', t('account'))}
            </details>
          )}
        </Card>
        <h2>{t('importWillRead')}</h2>
        <ul className="card ops" aria-live="polite">
          {first.map((row, i) => (
            <li key={i} className="op">
              <div className="plain">
                <span className="who">{row.label || t('importNoLabel')}</span>
                <span className="amount">
                  {row.amount ? <Money value={row.amount.amount} currency={row.amount.currency} signed /> : row.raw.amount}
                </span>
                <span className="sub">{row.date ? day(row.date) : row.raw.date}</span>
                {!(row.date && row.amount) && (
                  <span className="sub warn">
                    <TriangleAlert aria-hidden="true" />
                    {t(!row.date ? 'importBadDate' : 'importBadAmount')}
                  </span>
                )}
              </div>
            </li>
          ))}
        </ul>
        <Button variant="primary" type="submit" isDisabled={!mappingReady(m)}>
          {t('importRight')}
        </Button>
      </form>
    </Page>
  )
}
