// The entry and the change of an operation, and the entry of a transfer.
import { useQuery } from '@tanstack/react-query'
import { ArrowLeftRight, Split } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { amountError } from '../accounts/fields'
import { api, ApiError, type Operation } from '../api/client'
import { resolveConflict, type Wanted } from '../api/conflict'
import { accountsQuery, categoriesQuery, useRefresh, type Account, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput, type Direction } from '../lib/amountInput'
import { parseDateInput, today } from '../lib/dateInput'
import { newId } from '../lib/newId'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { LogoPicker } from '../ui/LogoPicker'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { belongs, CategoryPicker } from './CategoryPicker'
import { categoryOrder, divide, negate, refunds, type Line, type Mode, type SplitInput } from './entry'
import { AccountRow, DateRow, Details, typed, writtenDate } from './fields'
import { PayeeField, usePayees } from './PayeeField'
import { SplitEditor } from './SplitEditor'
import { useTransfer } from './TransferForm'

const lastAccount = 'talent.account'

// With storage blocked, even reading `localStorage` throws.
const remembered = () => {
  try {
    return localStorage.getItem(lastAccount)
  } catch {
    return null
  }
}

type Props = {
  /** The operation to change; without it, a new one. */
  initial?: Operation
  /** The account to empty: opens on a transfer. */
  empty?: string
  /** Called once the server has it. `newPayee` when the name was not known. */
  onSaved: (saved: Operation, newPayee: boolean) => void
}

export function EntryForm(props: Props) {
  const { space } = useSession()
  const accounts = useQuery(accountsQuery(space.id))
  const categories = useQuery(categoriesQuery(space.id))
  // Which categories are the usual ones: the API counts nothing, so the latest operations say it.
  const recent = useQuery({
    queryKey: ['operations', space.id, 'usage'],
    queryFn: async () => (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query: { limit: 200 } } })).data!,
  })
  // Once shown, the form stays: a failed reload must not take away what is typed.
  if (!accounts.data || !categories.data || !recent.data) return <Pending queries={[accounts, categories, recent]} />
  return <Form {...props} accounts={accounts.data.accounts} categories={categories.data} recent={recent.data.operations} />
}

function Form({ initial, empty, onSaved, accounts, categories, recent }: Props & { accounts: Account[]; categories: Category[]; recent: Operation[] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const form = useRef<HTMLFormElement>(null)
  const amountRef = useRef<HTMLInputElement>(null)
  useKeyboardInset(form)

  const side = initial?.transfer
  const usable = accounts.filter(
    (a) => a.id === initial?.account_id || (!a.closed && (a.level === 'edit' || a.level === 'holder') && (!initial || a.currency === initial.amount.currency)),
  )
  const [emptied] = useState(() => usable.find((a) => a.id === empty))
  const [ordered] = useState(() => categoryOrder(categories, recent))

  const [opened] = useState(today)
  const [id] = useState(newId)
  const [kind, setKind] = useState<Direction | 'transfer'>(() =>
    emptied ? 'transfer' : initial && !initial.amount.amount.startsWith('-') && /[1-9]/.test(initial.amount.amount) ? 'income' : 'expense',
  )
  const direction: Direction = kind === 'income' ? 'income' : 'expense'
  const [amountText, setAmount] = useState(() => {
    const amount = emptied?.balance?.amount ?? initial?.amount.amount
    return amount ? typed(amount.replace('-', ''), i18n.language) : ''
  })
  const [dateText, setDateText] = useState(() => writtenDate(initial?.operated_on ?? initial?.booked_on ?? opened))
  const [payee, setPayee] = useState(initial?.payee ?? '')
  const [chosenAccount, setAccount] = useState(initial?.account_id)
  // Undefined: not chosen, a known payee may propose. Null: no category, by choice.
  const [chosenCategory, setCategory] = useState<string | null | undefined>(
    initial ? (initial.splits.find((s) => s.kind === 'category')?.category_id ?? null) : undefined,
  )
  const [note, setNote] = useState(initial?.note ?? '')
  const [valueOn, setValueOn] = useState(initial?.value_on ?? '')
  const [mode, setMode] = useState<Mode>('amounts')
  const [lines, setLines] = useState<Line[] | undefined>(() => {
    if (!initial || side || initial.splits.length < 2) return undefined
    const sign = initial.amount.amount.startsWith('-') ? -1 : 1
    return initial.splits.map((s) => ({
      kind: s.kind === 'adjustment' ? 'adjustment' : 'category',
      category: s.category_id ?? null,
      // Written like the operation itself: without its sign.
      text: typed((sign < 0 ? negate(s.amount) : s.amount).amount, i18n.language),
      refund: s.refund,
      note: s.note,
    }))
  })
  const [asked, setAsked] = useState(false)
  const [logoFor, setLogoFor] = useState<string>()

  const { known, suggestions } = usePayees(space.id, payee)
  const proposed = usable.some((a) => a.id === known?.account_id) ? known!.account_id : undefined
  const stored = remembered()
  const accountId =
    chosenAccount ?? proposed ?? (usable.some((a) => a.id === stored) ? stored! : (usable[0]?.id ?? ''))
  const account = usable.find((a) => a.id === accountId)
  const currency = account?.currency ?? 'CHF'
  const fits = (c?: Category) => !!c && (belongs(c, direction) || (direction === 'income' && !!known?.refund))
  const proposal = categories.find((c) => c.id === known?.category_id)
  const categoryId = chosenCategory !== undefined ? chosenCategory : fits(proposal) ? proposal!.id : null
  const category = categories.find((c) => c.id === categoryId)

  const transfer = useTransfer({
    accounts: usable,
    categories,
    first: accountId,
    empty: emptied,
    amountText,
    dateText,
    setDateText,
    opened,
    asked,
  })

  const parsed = parseAmountInput(amountText, currency, direction)
  const amount = 'error' in parsed ? undefined : parsed.amount
  const date = parseDateInput(dateText, opened)
  const senses = new Map(categories.map((c) => [c.id, c.sense]))
  const division = lines && divide(lines, mode, amount, direction, senses)

  // What would be written, when all of it can be read.
  function body() {
    if (!amount || !date || !account) return undefined
    const before = initial?.splits
    let splits: SplitInput[] | undefined
    if (side) {
      if (before!.length === 1) splits = [{ kind: 'transfer', amount }]
    } else if (division) {
      splits = division.splits
      if (!splits) return undefined
    } else {
      // A note on the only line, and a refund already marked, stay with it.
      const only = before?.length === 1 ? before[0] : undefined
      const kept = only && (only.category_id ?? null) === categoryId ? only.refund : undefined
      splits = [
        {
          ...(only?.kind === 'adjustment' ? { kind: 'adjustment' as const } : { category_id: categoryId }),
          amount,
          refund: refunds({ category: categoryId, text: '', refund: kept }, direction, senses),
          ...(only?.note && { note: only.note }),
        },
      ]
    }
    return { account_id: account.id, amount, operated_on: date, value_on: valueOn || null, payee: payee.trim(), note, ...(splits && { splits }) }
  }
  const [before] = useState(() => (initial ? body() : undefined))

  async function change(wanted: NonNullable<ReturnType<typeof body>>) {
    // Only what changed: the server refuses some fields by their presence alone.
    const changed = Object.fromEntries(
      Object.entries(wanted).filter(([key, value]) => JSON.stringify(value) !== JSON.stringify(before?.[key as keyof typeof wanted])),
    ) as Wanted
    if (Object.keys(changed).length === 0) return initial!
    try {
      const { data } = await api.PATCH('/spaces/{space}/operations/{id}', {
        params: { path: { space: space.id, id: initial!.id } },
        body: { ...changed, version: initial!.version },
      })
      return data!
    } catch (failure) {
      // The same change sent twice, the first answer lost: it is done.
      if (failure instanceof ApiError && failure.current && resolveConflict(changed, initial!, failure.current).done) return failure.current
      throw failure
    }
  }

  async function save() {
    let saved: Operation | undefined
    if (kind === 'transfer') {
      saved = await transfer.save()
    } else {
      const wanted = body()
      if (!wanted) return
      if (initial) saved = await change(wanted)
      else {
        const { data } = await api.POST('/spaces/{space}/operations', { params: { path: { space: space.id } }, body: { id, ...wanted } })
        saved = data!
      }
      try {
        localStorage.setItem(lastAccount, wanted.account_id)
      } catch {
        // Not remembered.
      }
    }
    if (!saved) return
    void refresh()
    onSaved(saved, kind !== 'transfer' && !known && !!saved.payee_id && !saved.logo)
  }

  function submit() {
    setAsked(true)
    const unreadable = kind === 'transfer' ? !amountText.trim() || !!transfer.amountError : !amount
    if (unreadable) amountRef.current?.focus()
    if (!busy) void run(save)
  }

  if (usable.length === 0) {
    return (
      <div className="entry-body">
        <p className="card">{t('noUsableAccount')}</p>
        <Link to="/accounts/new" className="button primary">
          {t('createAnAccount')}
        </Link>
      </div>
    )
  }

  // While a calculation is being typed, it is not yet a mistake.
  const unfinished = /[-+−*×/÷(.,]\s*$/.test(amountText)
  const refusal =
    kind === 'transfer'
      ? unfinished && !asked
        ? undefined
        : transfer.amountError
      : 'error' in parsed && (asked || (amountText.trim() && !unfinished))
        ? !amountText.trim()
          ? t('amountRequired')
          : parsed.error === 'minus'
            ? t('amountSign')
            : amountError(t, parsed.error, amountText, currency)
        : undefined
  const sentAmount = kind === 'transfer' ? parseAmountInput(amountText, transfer.currency, 'income') : parsed
  const shown = 'error' in sentAmount ? undefined : sentAmount.amount
  const locked = side && initial!.splits.length > 1
  const blocked = kind !== 'transfer' && !!division && !division.splits
  const counterpart =
    side && (side.counterpart === 'not_shared' ? t('notShared') : side.counterpart === 'awaited' ? t('awaited') : accounts.find((a) => a.id === side.counterpart)?.name)

  return (
    <>
      <form
        ref={form}
        className="entry-form"
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          if (!blocked) submit()
        }}
      >
        <div className="hero entry-hero">
          {!side && (
            <fieldset>
              <legend className="sr-only">{t('sense')}</legend>
              <div className="segments">
                {(initial ? (['expense', 'income'] as const) : (['expense', 'income', 'transfer'] as const)).map((value) => (
                  <label key={value}>
                    <input
                      type="radio"
                      name="kind"
                      checked={kind === value}
                      onChange={() => {
                        setKind(value)
                        setAsked(false)
                        // A category of the other sense is no longer what was meant.
                        const chosen = categories.find((c) => c.id === chosenCategory)
                        if (value !== 'transfer' && chosen && !belongs(chosen, value)) setCategory(undefined)
                      }}
                    />
                    <span>{value === 'transfer' ? t('transfer') : t(`sense_${value}`)}</span>
                  </label>
                ))}
              </div>
            </fieldset>
          )}
          <label className="sr-only" htmlFor="amount">
            {t(kind === 'transfer' ? 'sentAmount' : 'amount')}
          </label>
          <input
            id="amount"
            ref={amountRef}
            className="calc"
            // The system keyboard: no keypad is drawn, and calculations are for those who have the signs.
            inputMode="decimal"
            enterKeyHint="done"
            autoComplete="off"
            autoFocus
            readOnly={locked}
            placeholder={t(kind === 'transfer' ? 'sentAmount' : 'amount')}
            value={amountText}
            aria-invalid={refusal ? true : undefined}
            aria-describedby={refusal ? 'amount-error' : undefined}
            onChange={(event) => setAmount(event.target.value)}
          />
          <output className={shown ? 'entry-total' : 'entry-total none'} htmlFor="amount">
            <Money
              value={shown?.amount ?? '0'}
              currency={kind === 'transfer' ? transfer.currency : currency}
              signed={kind !== 'transfer'}
              emphasis
            />
          </output>
          {refusal && (
            <p id="amount-error" className="amount-error" role="alert">
              {refusal}
            </p>
          )}
        </div>
        <div className="entry-body">
          {kind === 'transfer' ? (
            transfer.body
          ) : (
            <>
              {side ? (
                <p className="card row">
                  <ArrowLeftRight aria-hidden="true" />
                  <span>
                    {t(direction === 'expense' ? 'transferTo' : 'transferFrom', { account: counterpart })}
                    <small className="hint"> · {account?.name}</small>
                  </span>
                </p>
              ) : (
                <>
                  <PayeeField
                    label={t(direction === 'expense' ? 'payeeExpense' : 'payeeIncome')}
                    value={payee}
                    onChange={setPayee}
                    known={known}
                    suggestions={suggestions}
                    look={category}
                    onAddLogo={(p) => setLogoFor(p.name)}
                  />
                  {!lines && <CategoryPicker ordered={ordered} direction={direction} value={categoryId} onChange={setCategory} />}
                  {lines && division && (
                    <SplitEditor
                      lines={lines}
                      onChange={setLines}
                      mode={mode}
                      onMode={setMode}
                      division={division}
                      categories={categories}
                      direction={direction}
                      total={amount}
                      onSingle={() => {
                        setCategory(lines[0]?.category ?? null)
                        setLines(undefined)
                      }}
                    />
                  )}
                </>
              )}
              <div className="card rows">
                {!side && <AccountRow label={t('account')} accounts={usable} value={accountId} onChange={setAccount} />}
                <DateRow value={dateText} onChange={setDateText} opened={opened} invalid={asked && !date} />
                {!side && !lines && (
                  <button
                    type="button"
                    className="row"
                    onClick={() => {
                      setMode('amounts')
                      setLines([
                        { category: categoryId, text: '' },
                        { category: null, text: '' },
                      ])
                    }}
                  >
                    <span className="mark">
                      <Split aria-hidden="true" />
                    </span>
                    <span className="row-label">{t('split')}</span> <span className="row-value">{t('oneCategory')}</span>
                  </button>
                )}
              </div>
              <Details>
                <label className="field">
                  <span>{t('note')}</span>
                  <input value={note} maxLength={2000} autoComplete="off" onChange={(event) => setNote(event.target.value)} />
                </label>
                <label className="field">
                  <span>{t('valueDate')}</span>
                  <input type="date" value={valueOn} onChange={(event) => setValueOn(event.target.value)} />
                </label>
              </Details>
            </>
          )}
        </div>
        <div className="entry-save">
          <ErrorMessage error={error} />
          <Button variant="primary" type="submit" isPending={busy} isDisabled={blocked}>
            {t(kind === 'transfer' ? 'saveTransfer' : 'save')}
          </Button>
        </div>
      </form>
      {/* Outside the form: the picker has one of its own. */}
      {logoFor && <PayeeLogo name={logoFor} onClose={() => setLogoFor(undefined)} />}
    </>
  )
}

function PayeeLogo({ name, onClose }: { name: string; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { known } = usePayees(space.id, name)
  return (
    <Dialog title={t('logoOf', { name })} onClose={onClose}>
      {known && <LogoPicker of="payees" id={known.id} name={known.name} label={t('payeeSite')} logo={known.logo} onChange={refresh} />}
      <Button variant="link" onPress={onClose}>
        {t('close')}
      </Button>
    </Dialog>
  )
}

/** The keyboard of a phone covers the page without resizing it: the save button is lifted above it. */
function useKeyboardInset(ref: React.RefObject<HTMLFormElement | null>) {
  useEffect(() => {
    const view = window.visualViewport
    if (!view) return
    const move = () => {
      // Zoomed in, the difference is not a keyboard.
      const hidden = view.scale === 1 ? Math.max(0, window.innerHeight - view.height - view.offsetTop) : 0
      ref.current?.style.setProperty('--keyboard', `${hidden}px`)
    }
    view.addEventListener('resize', move)
    view.addEventListener('scroll', move)
    return () => {
      view.removeEventListener('resize', move)
      view.removeEventListener('scroll', move)
    }
  }, [ref])
}
