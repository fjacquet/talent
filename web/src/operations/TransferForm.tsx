// Money from one of one's accounts to another, with a fee and, between two currencies, both amounts.
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Account, Category } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { parseDateInput } from '../lib/dateInput'
import { newId } from '../lib/newId'
import { formatMoney, type Money as Amount } from '../money/money'
import { Money } from '../ui/Money'
import { amountError } from '../accounts/fields'
import { tree } from './CategoryPicker'
import { useConflict, type Saved } from './ConflictDialog'
import { negate, transferParts, unfinished } from './entry'
import { AccountRow, DateRow, Details, typed } from './fields'
import { feeOf, groupsOf, transferValues, useTransferTarget, type Sides, type TransferValues } from './transferSides'

/** `empty` is the account that is being emptied: the transfer takes all it holds, or fills its debt. */
export function useTransfer({
  accounts,
  categories,
  first,
  empty,
  elsewhere,
  amountText,
  dateText,
  setDateText,
  opened,
  asked,
  sides,
  done,
}: {
  accounts: Account[]
  categories: Category[]
  /** The account to start from. */
  first: string
  empty?: Account
  /** The debt to fill is in a currency of its own: it is what must arrive. */
  elsewhere: boolean
  amountText: string
  dateText: string
  setDateText: (text: string) => void
  opened: string
  asked: boolean
  /** Both sides of the transfer that is being corrected: its accounts stay. */
  sides?: Sides
  /** Called once a conflict is settled. */
  done: (saved: Saved) => void
}) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  // The same ids until the server has answered: sent again after a cut, nothing is written twice.
  const [ids] = useState(() => ({ id: newId(), out_id: newId(), in_id: newId() }))
  const [pair, setPair] = useState(() => {
    if (sides) return { from: sides.out.account_id, to: sides.in.account_id }
    const start = empty?.id ?? first
    const currency = accounts.find((a) => a.id === start)?.currency
    const others = accounts.filter((a) => a.id !== start)
    const usual = others.find((a) => a.id === first)
    const alike = others.find((a) => a.currency === currency)
    // A debt is filled, not emptied, and from its own currency when an account has it.
    const debt = empty?.balance?.amount.startsWith('-')
    const other = ((debt ? (usual?.currency === currency ? usual : alike) : usual) ?? usual ?? alike ?? others[0])?.id ?? ''
    return debt ? { from: other, to: start } : { from: start, to: other }
  })
  const [was] = useState(() => sides && transferValues(sides))
  const [receivedText, setReceived] = useState(() => {
    if (sides && was!.sent.currency !== was!.received.currency) return typed(was!.received.amount, i18n.language)
    return elsewhere ? typed(empty!.balance!.amount.replace('-', ''), i18n.language) : ''
  })
  const receivedId = useId()
  const feeId = useId()
  const [feeText, setFee] = useState(() => (sides && feeOf(sides.out) ? typed(feeOf(sides.out)!.amount, i18n.language) : ''))
  const [chosenFee, setFeeCategory] = useState<string | undefined>(sides && feeOf(sides.out) ? (was!.fee_category_id ?? '') : undefined)
  const [note, setNote] = useState(was?.note ?? '')
  const [receivedNote, setReceivedNote] = useState(was?.received_note ?? '')

  const from = accounts.find((a) => a.id === pair.from)
  const to = accounts.find((a) => a.id === pair.to)
  const currency = from?.currency ?? 'CHF'
  const exchange = !!to && to.currency !== currency
  const feeCategory = chosenFee ?? categories.find((c) => c.icon === 'receipt')?.id ?? ''

  const read = (text: string, into: string): { amount?: Amount; error?: string } => {
    if (!text.trim()) return { error: t('amountRequired') }
    const parsed = parseAmountInput(text, into, 'income')
    if ('error' in parsed) return { error: parsed.error === 'minus' ? t('noSign') : amountError(t, parsed.error, text, into) }
    return /[1-9]/.test(parsed.amount.amount) ? { amount: parsed.amount } : { error: t('amountRequired') }
  }
  const sent = read(amountText, currency)
  const fee = feeText.trim() ? read(feeText, currency) : {}
  const received = exchange && receivedText.trim() ? read(receivedText, to!.currency) : {}
  const parts = sent.amount && to && !fee.error ? transferParts({ sent: sent.amount, fee: fee.amount, to: to.currency, received: received.amount }) : {}
  const date = parseDateInput(dateText, opened)
  const tooMuch = !!sent.amount && !!fee.amount && !parts.converted

  const shown = (text: string, error?: string) => (asked || !unfinished(text) ? error : undefined)
  const receivedError = !exchange
    ? undefined
    : receivedText.trim()
      ? shown(receivedText, received.error)
      : asked
        ? t('receivedRequired')
        : undefined
  const feeError = shown(feeText, fee.error) ?? (tooMuch ? t('feeTooHigh') : undefined)

  /** An account chosen on one side leaves the other. */
  const choose = (side: 'from' | 'to', id: string) => {
    const other = side === 'from' ? 'to' : 'from'
    const next = { ...pair, [side]: id, ...(pair[other] === id && { [other]: pair[side] }) } as typeof pair
    // What arrives was typed in a currency.
    const into = (account: string) => accounts.find((a) => a.id === account)?.currency
    if (into(next.to) !== into(pair.to)) setReceived('')
    setPair(next)
  }

  /** The date that the form showed for the side that was opened. */
  const dateOf = (s: Sides) => was!.dates[s.own === s.out.id ? 0 : 1]
  const target = useTransferTarget({ sides, categories, done })
  const conflict = useConflict(target)

  async function save(): Promise<Saved | undefined> {
    if (!from || !to || !sent.amount || !parts.received || !date || fee.error) return
    if (sides) {
      const mine: TransferValues = {
        sent: sent.amount,
        received: parts.received,
        fee: fee.amount ?? null,
        fee_category_id: fee.amount ? feeCategory || null : null,
        // Left as it was, each side keeps its own date.
        dates: date === dateOf(sides) ? was!.dates : [date, date],
        note,
        received_note: receivedNote,
      }
      const keys = groupsOf.map((g) => g.key).filter((key) => target.canon(key, mine) !== target.canon(key, was!))
      if (!keys.length) return { operation: target.own(sides), written: 'none' }
      return conflict.save(sides, mine, () => target.send(sides, mine, keys))
    }
    const { data } = await api.POST('/spaces/{space}/transfers', {
      params: { path: { space: space.id } },
      body: {
        ...ids,
        from: from.id,
        to: to.id,
        sent: sent.amount,
        received: parts.received,
        fee: fee.amount ?? null,
        fee_category_id: fee.amount ? feeCategory || null : null,
        date,
        note,
      },
    })
    return { operation: data!.operations.find((o) => o.id === ids.out_id)!, written: 'yes' }
  }

  const money = (m: Amount) => formatMoney(m, i18n.language)
  const feeName = categories.find((c) => c.id === feeCategory)?.name ?? t('noCategory')
  // With fewer than two accounts, the save button says why.
  const body = accounts.length < 2 ? null : (
    <>
      {sides ? (
        <dl className="card facts">
          <div>
            <dt>{t('from')}</dt>
            <dd>{from?.name}</dd>
          </div>
          <div>
            <dt>{t('to')}</dt>
            <dd>{to?.name}</dd>
          </div>
        </dl>
      ) : (
        <div className="card rows">
          <AccountRow label={t('from')} accounts={accounts} value={pair.from} onChange={(id) => choose('from', id)} />
          <AccountRow label={t('to')} accounts={accounts} value={pair.to} onChange={(id) => choose('to', id)} />
        </div>
      )}
      <div className="card">
        {exchange && (
          <>
            <label className="field">
              <span>{t('received', { currency: to!.currency })}</span>
              <input
                inputMode="decimal"
                autoComplete="off"
                value={receivedText}
                aria-invalid={receivedError ? true : undefined}
                aria-describedby={receivedError ? receivedId : undefined}
                onChange={(event) => setReceived(event.target.value)}
              />
            </label>
            {receivedError && (
              <p id={receivedId} className="error" role="alert">
                {receivedError}
              </p>
            )}
          </>
        )}
        <label className="field">
          <span>{t('fee')}</span>
          <input
            inputMode="decimal"
            autoComplete="off"
            placeholder={t('noFee')}
            value={feeText}
            aria-invalid={feeError ? true : undefined}
            aria-describedby={feeError ? feeId : undefined}
            onChange={(event) => setFee(event.target.value)}
          />
        </label>
        {feeError && (
          <p id={feeId} className="error" role="alert">
            {feeError}
          </p>
        )}
        {feeText.trim() && (
          <label className="field">
            <span>{t('feeCategory')}</span>
            <select value={feeCategory} onChange={(event) => setFeeCategory(event.target.value)}>
              <option value="">{t('noCategory')}</option>
              {tree(categories)
                .filter((c) => c.sense !== 'income')
                .map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.parent_id ? `\u2003${c.name}` : c.name}
                  </option>
                ))}
            </select>
          </label>
        )}
      </div>
      {parts.rate && (
        <div className="ratebox" aria-live="polite">
          <span>{t('rate')}</span>
          <strong>
            1 {currency} = {new Intl.NumberFormat(i18n.language, { maximumFractionDigits: 12 }).format(parts.rate.toSignificantDigits(5).toFixed() as `${number}`)} {to!.currency}
          </strong>
          <small>
            {t('rateFrom', { received: money(parts.received!), converted: money(parts.converted!) })}
            {fee.amount && ` ${t('rateFee', { sent: money(sent.amount!), fee: money(fee.amount) })}`}
          </small>
        </div>
      )}
      {sent.amount && parts.received && (
        <section aria-label={t('written')}>
          <h2 className="small">{t('written')}</h2>
          <ul className="card list written">
            <li>
              <span>{from!.name}</span>
              <Money value={negate(sent.amount).amount} currency={currency} signed />
              {fee.amount && (
                <small>
                  {t('feeIncluded', { fee: money(fee.amount) })} · {feeName}
                </small>
              )}
            </li>
            <li>
              <span>{to!.name}</span>
              <Money value={parts.received.amount} currency={parts.received.currency} signed />
            </li>
          </ul>
        </section>
      )}
      <div className="card rows">
        <DateRow value={dateText} onChange={setDateText} opened={opened} invalid={asked && !date} />
      </div>
      <Details>
        <label className="field">
          <span>{t(sides ? 'noteFrom' : 'note')}</span>
          <input value={note} maxLength={2000} autoComplete="off" onChange={(event) => setNote(event.target.value)} />
        </label>
        {sides && (
          <label className="field">
            <span>{t('noteTo')}</span>
            <input value={receivedNote} maxLength={2000} autoComplete="off" onChange={(event) => setReceivedNote(event.target.value)} />
          </label>
        )}
      </Details>
    </>
  )

  return { outId: ids.out_id, currency, amountError: amountText.trim() || asked ? sent.error : undefined, body, save, dialog: conflict.dialog }
}
