// The fields an account is made of, for creating one and for changing it.
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { components } from '../api/schema'
import { parseBalanceInput, type AmountError } from '../lib/amountInput'
import { negated } from '../loans/model'
import { currencies, scaleOf } from '../money/money'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { typeIcons } from './AccountMark'

export type AccountType = components['schemas']['AccountType']

export type Draft = {
  name: string
  type: AccountType
  currency: string
  balance: string
  date: string
  iban: string
  note: string
  /** '', '2' or '3a'; counts only on a type that saves. */
  pension: Pension
}

export type Pension = '' | '2' | '3a'

const saves = (type: AccountType) => type === 'savings' || type === 'asset' || type === 'invest'

/** The mark to send: none on a type that cannot have one. */
export const markOf = (draft: Draft): Pension => (saves(draft.type) ? draft.pension : '')

export function amountError(t: ReturnType<typeof useTranslation>['t'], error: AmountError, text: string, currency: string) {
  const count = scaleOf(currency)
  switch (error) {
    case 'scale':
      return t(count ? 'amountScale' : 'amountWhole', { currency, count })
    case 'range':
      return t('amountRange')
    case 'zero':
      return t('amountZero')
    case 'separators':
      return t('amountSeparators')
    default:
      return t(/\p{L}/u.test(text) ? 'amountNumber' : 'amountUnreadable')
  }
}

/** What the books keep of the opening typed: a loan owes what is typed. */
export const opening = (type: AccountType, money: { amount: string; currency: string }) =>
  type === 'loan' ? { ...money, amount: negated(money.amount) } : money

export function AccountFields({
  draft,
  change,
  invalid,
  ibanLast4,
  underIban,
}: {
  draft: Draft
  change: (part: Partial<Draft>) => void
  /** The field the server refused. */
  invalid?: string
  ibanLast4?: string
  /** For a new account: the IBAN comes first, with this under it, as it fills the rest. */
  underIban?: ReactNode
}) {
  const { t } = useTranslation()
  const parsed = parseBalanceInput(draft.balance, draft.currency)
  const refused = (field: string) => (invalid === field ? t('error_invalid_request') : undefined)
  const iban = (
    <Field
      label={t('iban')}
      hint={ibanLast4 ? t('ibanKept', { last4: ibanLast4 }) : underIban ? t('ibanHint') : t('optional')}
      value={draft.iban}
      onChange={(iban) => change({ iban })}
      maxLength={42}
      autoComplete="off"
      error={refused('iban')}
    />
  )
  return (
    <>
      {underIban && (
        <>
          {iban}
          {underIban}
        </>
      )}
      <Field label={t('name')} value={draft.name} onChange={(name) => change({ name })} isRequired maxLength={100} autoComplete="off" error={refused('name')} />
      <label className="field">
        <span>{t('type')}</span>
        <select value={draft.type} onChange={(event) => change({ type: event.target.value as AccountType })}>
          {(Object.keys(typeIcons) as AccountType[]).map((type) => (
            <option key={type} value={type}>
              {t(`type_${type}`)}
            </option>
          ))}
        </select>
      </label>
      {saves(draft.type) && (
        <label className="field">
          <span>{t('pension')}</span>
          <select value={draft.pension} onChange={(event) => change({ pension: event.target.value as Pension })}>
            <option value="">{t('pensionNone')}</option>
            <option value="2">{t('pension2')}</option>
            <option value="3a">{t('pension3a')}</option>
          </select>
        </label>
      )}
      <label className="field">
        <span>{t('currency')}</span>
        <select value={draft.currency} onChange={(event) => change({ currency: event.target.value })}>
          {currencies.map((currency) => (
            <option key={currency}>{currency}</option>
          ))}
        </select>
      </label>
      {/* The browser checks the text too, so that a refused amount never leaves and stays as typed. */}
      <Field
        label={t(draft.type === 'loan' ? 'loanDue' : 'openingBalance')}
        hint={t(draft.type === 'loan' ? 'loanDueHint' : 'openingHint')}
        value={draft.balance}
        onChange={(balance) => change({ balance })}
        isRequired
        validate={(text) => {
          const parsed = parseBalanceInput(text, draft.currency)
          if ('error' in parsed) return amountError(t, parsed.error, text, draft.currency)
          return draft.type === 'loan' && parsed.amount.amount.startsWith('-') ? t('loanDuePositive') : true
        }}
        // Not "decimal": the iPhone keyboard of that kind has no minus sign.
        inputProps={{ autoComplete: 'off' }}
        error={refused('opening_balance')}
      />
      {'calculated' in parsed && parsed.calculated && (
        <p className="hint">
          = <Money value={parsed.amount.amount} currency={draft.currency} />
        </p>
      )}
      <Field label={t('openingDate')} hint={t('openingDateHint')} value={draft.date} onChange={(date) => change({ date })} isRequired inputProps={{ type: 'date' }} error={refused('opening_date')} />
      {!underIban && iban}
      <Field label={t('note')} hint={t('optional')} value={draft.note} onChange={(note) => change({ note })} maxLength={2000} autoComplete="off" error={refused('note')} />
    </>
  )
}
