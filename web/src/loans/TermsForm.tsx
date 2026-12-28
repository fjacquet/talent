// The terms of a loan, as they were agreed with the lender.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { categoriesQuery, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { CategoryOptions } from '../operations/CategoryOptions'
import { tree } from '../operations/CategoryPicker'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { parseRate, type Loan } from './model'

type Props = { account: Account; accounts: Account[]; terms: Loan['terms']; onClose: () => void; onDone: () => Promise<void> }

export function TermsForm({ account, accounts, terms, onClose, onDone }: Props) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const categories = useQuery(categoriesQuery(space.id))
  const { currency } = account
  const typed = (amount: string | undefined) => (i18n.language === 'fr' ? (amount ?? '').replace('.', ',') : (amount ?? ''))
  const [draft, setDraft] = useState({
    kind: terms?.kind ?? 'fixed',
    every: String(terms?.every_months ?? 1),
    first: terms?.first_on ?? today(),
    count: String(terms?.instalments ?? ''),
    insurance: typed(terms?.insurance.amount),
    paying: terms?.paying_account_id ?? '',
    interest: terms?.interest_category_id ?? '',
    insured: terms?.insurance_category_id ?? '',
    rates: terms?.rates.map((r) => ({ from: r.from_on, rate: typed(r.rate), repayment: typed(r.repayment?.amount) })) ?? [{ from: '', rate: '', repayment: '' }],
  })
  const change = (part: Partial<typeof draft>) => setDraft((d) => ({ ...d, ...part }))
  const changeRate = (at: number, part: Partial<(typeof draft.rates)[number]>) =>
    setDraft((d) => ({ ...d, rates: d.rates.map((r, i) => (i === at ? { ...r, ...part } : r)) }))
  // An empty amount is none.
  const money = (text: string) => parseAmountInput(text.trim() || '0', currency, 'income')
  const validMoney = (text: string) => {
    const read = money(text)
    return 'error' in read ? amountError(t, read.error, text, currency) : true
  }
  const fixed = draft.kind === 'fixed'
  const expenses = tree(categories.data ?? []).filter((c) => c.sense !== 'income')

  async function save() {
    const insurance = money(draft.insurance)
    const rates = draft.rates.map((r) => ({ rate: parseRate(r.rate), repayment: money(r.repayment), from: r.from || draft.first }))
    if ('error' in insurance) return
    const body = []
    for (const r of rates) {
      if (!r.rate || 'error' in r.repayment) return // the fields say why
      body.push({ from_on: r.from, rate: r.rate, ...(/[1-9]/.test(r.repayment.amount.amount) && { repayment: r.repayment.amount }) })
    }
    await api.PUT('/spaces/{space}/accounts/{id}/loan', {
      params: { path: { space: space.id, id: account.id } },
      body: {
        kind: draft.kind,
        every_months: Number(draft.every) as 1 | 3 | 6 | 12,
        first_on: draft.first,
        ...(fixed && { instalments: Number(draft.count) }),
        insurance: insurance.amount,
        rates: body,
        interest_category_id: draft.interest || null,
        insurance_category_id: draft.insured || null,
        paying_account_id: draft.paying || null,
      },
    })
    await onDone()
    toast({ message: t('saved') })
  }

  const select = (label: string, value: string, onChange: (value: string) => void, options: React.ReactNode) => (
    <label className="field">
      <span>{label}</span>
      <select value={value} onChange={(event) => onChange(event.target.value)}>
        {options}
      </select>
    </label>
  )
  return (
    <Dialog title={t('loanTerms')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(save)
        }}
      >
        {select(
          t('loanKind'),
          draft.kind,
          (kind) => change({ kind: kind as 'fixed' | 'interest' }),
          <>
            <option value="fixed">{t('loanFixed')}</option>
            <option value="interest">{t('loanMortgage')}</option>
          </>,
        )}
        {select(
          t('loanEvery'),
          draft.every,
          (every) => change({ every }),
          [1, 3, 6, 12].map((n) => (
            <option key={n} value={n}>
              {t('loanMonths', { count: n })}
            </option>
          )),
        )}
        <Field label={t('loanFirst')} value={draft.first} onChange={(first) => change({ first })} isRequired inputProps={{ type: 'date' }} />
        {fixed && <Field label={t('loanCount')} value={draft.count} onChange={(count) => change({ count })} isRequired inputProps={{ type: 'number', min: 1, max: 1200, step: 1 }} />}
        {draft.rates.map((r, i) => (
          <fieldset key={i}>
            <legend>{i === 0 ? t('loanRate') : t('loanRateChange')}</legend>
            {i > 0 && <Field label={t('loanFrom')} value={r.from} onChange={(from) => changeRate(i, { from })} isRequired inputProps={{ type: 'date' }} />}
            <Field
              label={t('loanRatePercent')}
              value={r.rate}
              onChange={(rate) => changeRate(i, { rate })}
              isRequired
              validate={(text) => parseRate(text) !== null || t('loanRateWrong')}
              inputProps={{ autoComplete: 'off', inputMode: 'decimal' }}
            />
            <Field
              label={fixed ? t('loanFixedAmount') : t('loanRepayment')}
              hint={fixed ? t('loanFixedHint') : t('loanRepaymentHint')}
              value={r.repayment}
              onChange={(repayment) => changeRate(i, { repayment })}
              validate={validMoney}
              inputProps={{ autoComplete: 'off', inputMode: 'decimal' }}
            />
            {i > 0 && (
              <Button variant="link" onPress={() => change({ rates: draft.rates.filter((_, at) => at !== i) })}>
                {t('loanRateRemove')}
              </Button>
            )}
          </fieldset>
        ))}
        <Button variant="link" onPress={() => change({ rates: [...draft.rates, { from: '', rate: '', repayment: '' }] })}>
          {t('loanRateAdd')}
        </Button>
        <Field label={t('loanInsurancePer')} hint={t('optional')} value={draft.insurance} onChange={(insurance) => change({ insurance })} validate={validMoney} inputProps={{ autoComplete: 'off', inputMode: 'decimal' }} />
        {select(
          t('loanPaying'),
          draft.paying,
          (paying) => change({ paying }),
          <>
            <option value="">{t('loanNone')}</option>
            {accounts
              .filter((a) => a.id !== account.id && a.type !== 'loan' && a.currency === currency && !a.closed && a.level !== 'balance')
              .map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
          </>,
        )}
        {(
          [
            ['interest', 'loanInterestCategory'],
            ['insured', 'loanInsuranceCategory'],
          ] as const
        ).map(([key, label]) => (
          <div key={key}>
            {select(
              t(label),
              draft[key],
              (value) => change({ [key]: value }),
              <>
                <option value="">{t('noCategory')}</option>
                <CategoryOptions categories={expenses} />
              </>,
            )}
          </div>
        ))}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
