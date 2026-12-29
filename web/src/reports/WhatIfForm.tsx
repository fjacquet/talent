// The imaginary amounts of the forecast: typed here, computed in the browser, sent nowhere.
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { amountError } from '../accounts/fields'
import { parseAmountInput, type Direction } from '../lib/amountInput'
import { dateText, shiftDate } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Button } from '../ui/Button'
import type { Hypothesis } from './whatIf'

const most = 5

export function WhatIfForm({ currency, today, list, onChange }: {
  currency: string
  today: string
  list: Hypothesis[]
  onChange: (list: Hypothesis[]) => void
}) {
  const { t, i18n } = useTranslation()
  const [way, setWay] = useState<Direction>('expense')
  const [text, setText] = useState('')
  const [from, setFrom] = useState(() => shiftDate(today, 1))
  const [monthly, setMonthly] = useState(true)
  const [error, setError] = useState<string>()
  const failed = useId()
  return (
    <details className="what-if" open={list.length > 0 || undefined}>
      <summary>{t('whatIf')}</summary>
      {list.length > 0 && (
        <ul>
          {list.map((h, i) => {
            const said = t(h.monthly ? 'whatIfEachMonth' : 'whatIfOnce', {
              amount: `${h.amount.amount.startsWith('-') ? '' : '+'}${formatMoney(h.amount, i18n.language)}`,
              date: dateText(h.from, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' }),
              interpolation: { escapeValue: false },
            })
            return (
              <li key={i}>
                <span>{said}</span>
                <Button variant="link" aria-label={`${t('remove')} : ${said}`} onPress={() => onChange(list.filter((_, n) => n !== i))}>
                  {t('remove')}
                </Button>
              </li>
            )
          })}
        </ul>
      )}
      {list.length >= most ? (
        <p className="hint">{t('whatIfMost', { count: most })}</p>
      ) : (
        <form
          onSubmit={(event) => {
            event.preventDefault()
            const parsed = parseAmountInput(text, currency, way)
            if ('error' in parsed) {
              setError(!text.trim() ? t('amountRequired') : parsed.error === 'minus' ? t('amountSign') : amountError(t, parsed.error, text, currency))
              return
            }
            onChange([...list, { amount: parsed.amount, from, monthly }])
            setText('')
            setError(undefined)
          }}
        >
          <label className="field">
            <span>{t('whatIfWay')}</span>
            <select value={way} onChange={(event) => setWay(event.target.value as Direction)}>
              <option value="expense">{t('whatIfLess')}</option>
              <option value="income">{t('whatIfMore')}</option>
            </select>
          </label>
          <label className="field">
            <span>{t('whatIfAmount')}</span>
            <input
              inputMode="decimal"
              autoComplete="off"
              value={text}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? failed : undefined}
              onChange={(event) => setText(event.target.value)}
            />
          </label>
          {error && (
            <p className="error" role="alert" id={failed}>
              {error}
            </p>
          )}
          <label className="field">
            <span>{t('whatIfFrom')}</span>
            {/* Nothing moves today: what is due now is already expected tomorrow. */}
            <input type="date" required min={shiftDate(today, 1)} value={from} onChange={(event) => setFrom(event.target.value)} />
          </label>
          <label className="what-if-monthly">
            <input type="checkbox" checked={monthly} onChange={(event) => setMonthly(event.target.checked)} />
            <span>{t('whatIfMonthly')}</span>
          </label>
          <Button type="submit">{t('whatIfAdd')}</Button>
        </form>
      )}
    </details>
  )
}
