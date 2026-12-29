// « Enregistrer l'échéance »: what was paid, from where, and what of it was spent.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { amountError } from '../accounts/fields'
import { api, ApiError } from '../api/client'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput, typedAmount } from '../lib/amountInput'
import { formatMoney } from '../money/money'
import { dateText, today } from '../lib/dateInput'
import { newId } from '../lib/newId'
import { canEdit } from '../operations/actions'
import { useUndo } from '../operations/UndoDialog'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { likely, type Loan } from './model'

type Props = { account: Account; accounts: Account[]; loan: Loan; onClose: () => void; onDone: () => Promise<void> }

export function RecordForm({ account, accounts, loan, onClose, onDone }: Props) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const row = loan.rows[0]
  const { currency } = account
  const typed = (amount: string) => typedAmount(amount, i18n.language)
  const payers = accounts.filter((a) => a.id !== account.id && a.type !== 'loan' && a.currency === currency && !a.closed && canEdit(a))
  const paying = payers.find((a) => a.id === loan.terms?.paying_account_id) ?? payers[0]
  // Where the money comes from: an account, or a transfer that has arrived, as "=" and its id.
  const arrived = likely(loan.transfers, row.day, row.payment.amount)
  const [source, setSource] = useState(arrived ? `=${arrived.id}` : (paying?.id ?? ''))
  const [draft, setDraft] = useState({
    // An instalment recorded early is paid today.
    date: row.day < today() ? row.day : today(),
    paid: typed(row.payment.amount),
    interest: typed(row.interest.amount),
    insurance: typed(row.insurance.amount),
  })
  // The same ids for this form: sent again after a lost answer, nothing is written twice.
  const [ids] = useState(() => ({ id: newId(), out_id: newId(), in_id: newId(), expense_id: newId() }))
  const existing = source.startsWith('=') ? source.slice(1) : undefined
  const parsed = (text: string) => parseAmountInput(text, currency, 'income')
  const amount = (key: 'paid' | 'interest' | 'insurance', label: string) => (
    <Field
      label={label}
      value={draft[key]}
      onChange={(value) => setDraft((d) => ({ ...d, [key]: value }))}
      isRequired
      validate={(text) => {
        const read = parsed(text)
        return 'error' in read ? amountError(t, read.error, text, currency) : true
      }}
      inputProps={{ autoComplete: 'off', inputMode: 'decimal' }}
    />
  )

  async function record() {
    const [paid, interest, insurance] = [parsed(draft.paid), parsed(draft.interest), parsed(draft.insurance)]
    if ('error' in paid || 'error' in interest || 'error' in insurance) return // the fields say why
    const spent = /[1-9]/.test(interest.amount.amount + insurance.amount.amount)
    const { expense_id, ...transfer } = ids
    await api.POST('/spaces/{space}/accounts/{id}/loan/instalments', {
      params: { path: { space: space.id, id: account.id } },
      body: {
        day: row.day,
        date: draft.date,
        paid: paid.amount,
        interest: interest.amount,
        insurance: insurance.amount,
        ...(spent && { expense_id }),
        ...(existing ? { existing_id: existing } : { ...transfer, from: source }),
      },
    })
    await onDone()
    // Nothing is written when a transfer that was there had nothing spent: nothing to take back.
    toast({ message: t('loanRecorded'), ...((spent || !existing) && { action: { label: t('undo'), run: undo } }) })
  }

  return (
    <Dialog title={t('loanRecordTitle', { date: dateText(row.day, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' }) })} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(record)
        }}
      >
        <label className="field">
          <span>{t('loanSource')}</span>
          <select value={source} onChange={(event) => setSource(event.target.value)} required>
            {payers.map((a) => (
              <option key={a.id} value={a.id}>
                {t('loanTransferFrom', { name: a.name })}
              </option>
            ))}
            {loan.transfers.map((x) => (
              <option key={x.id} value={`=${x.id}`}>
                {t('loanTransferThere', { date: dateText(x.date, i18n.language, { day: 'numeric', month: 'short' }), amount: formatMoney(x.amount, i18n.language) })}
              </option>
            ))}
          </select>
        </label>
        {!existing && (
          <>
            <Field label={t('date')} value={draft.date} onChange={(date) => setDraft((d) => ({ ...d, date }))} isRequired inputProps={{ type: 'date' }} />
            {amount('paid', t('loanPaid'))}
          </>
        )}
        {amount('interest', t('loanInterest'))}
        {amount('insurance', t('loanInsurance'))}
        <p className="hint">{t('loanRecordHint')}</p>
        {error instanceof ApiError && error.status === 403 ? <p role="alert">{t('loanRights')}</p> : <ErrorMessage error={error} />}
        <Button variant="primary" type="submit" isPending={busy}>
          {t('loanRecord')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
