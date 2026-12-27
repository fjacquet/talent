// Parts that the form of an operation and that of a transfer share.
import { Calendar, ChevronRight } from 'lucide-react'
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { AccountMark } from '../accounts/AccountMark'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, parseDateInput, shiftDate, shiftMonth, today } from '../lib/dateInput'

/** An amount as one types it in this language. */
export const typed = (amount: string, language: string) => (language === 'fr' ? amount.replace('.', ',') : amount)

export const writtenDate = (date: string) => date.split('-').reverse().join('.')

/** `opened` is the day the form was opened: midnight moves nothing under the eyes of who types. */
export function DateRow({ value, onChange, opened, invalid }: { value: string; onChange: (text: string) => void; opened: string; invalid?: boolean }) {
  const { t, i18n } = useTranslation()
  const id = useId()
  const date = parseDateInput(value, opened)
  const words =
    date &&
    (date === today() ? t('today') : dateText(date, i18n.language, { weekday: 'long', day: 'numeric', month: 'long' }))
  const set = (iso: string) => onChange(writtenDate(iso))
  return (
    <div className="row">
      <span className="mark pick">
        <Calendar aria-hidden="true" />
        <input
          type="date"
          aria-label={t('chooseDate')}
          value={date ?? ''}
          onChange={(event) => event.target.value && set(event.target.value)}
          onClick={(event) => event.currentTarget.showPicker?.()}
        />
      </span>
      <span className="row-label">
        <label htmlFor={id}>{t('date')}</label>
        <small className={invalid ? 'error' : undefined} role={invalid ? 'alert' : undefined}>
          {invalid ? t('dateUnreadable') : words}
        </small>
      </span>
      <input
        id={id}
        className="row-value"
        inputMode="numeric"
        autoComplete="off"
        value={value}
        aria-invalid={invalid || undefined}
        onChange={(event) => onChange(event.target.value)}
        onBlur={() => date && set(date)}
        onKeyDown={(event) => {
          const step = event.key === 'ArrowUp' ? 1 : event.key === 'ArrowDown' ? -1 : 0
          if (!step || !date) return
          event.preventDefault()
          set(event.shiftKey ? shiftMonth(date, step) : shiftDate(date, step))
        }}
      />
    </div>
  )
}

export function AccountRow({ label, accounts, value, onChange }: { label: string; accounts: Account[]; value: string; onChange: (id: string) => void }) {
  const { space } = useSession()
  const account = accounts.find((a) => a.id === value)
  return (
    <label className="row">
      {account && <AccountMark account={account} space={space.id} />}
      <span className="row-label">{label}</span>
      <select className="row-value" value={value} onChange={(event) => onChange(event.target.value)}>
        {/* None chosen: said, never another one shown in its place. */}
        {!account && (
          <option value="" disabled>
            —
          </option>
        )}
        {accounts.map((a) => (
          <option key={a.id} value={a.id}>
            {a.name} ({a.currency})
          </option>
        ))}
      </select>
      <ChevronRight aria-hidden="true" />
    </label>
  )
}

/** Of category lines: out of reports and budgets, or counted in a neighbouring budget period. */
export function BudgetFlags({ excluded, shift, onExcluded, onShift }: {
  excluded: boolean
  shift: number
  onExcluded: (excluded: boolean) => void
  onShift: (shift: number) => void
}) {
  const { t } = useTranslation()
  return (
    <>
      <label className="check">
        <input type="checkbox" checked={excluded} onChange={(event) => onExcluded(event.target.checked)} />
        {t('excludeLine')}
      </label>
      {!excluded && (
        <label className="field">
          <span>{t('budgetShift')}</span>
          <select value={shift} onChange={(event) => onShift(Number(event.target.value))}>
            <option value={-1}>{t('shiftBefore')}</option>
            <option value={0}>{t('shiftNone')}</option>
            <option value={1}>{t('shiftAfter')}</option>
          </select>
        </label>
      )}
    </>
  )
}

export function Details({ children }: { children: ReactNode }) {
  const { t } = useTranslation()
  return (
    <details className="more">
      <summary>{t('moreDetails')}</summary>
      <div className="card">{children}</div>
    </details>
  )
}
