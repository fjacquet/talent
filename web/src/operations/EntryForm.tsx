// The entry and the change of an operation, and the entry of a transfer.
import { useQuery } from '@tanstack/react-query'
import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError, type Operation } from '../api/client'
import { accountsQuery, categoriesQuery, useRefresh, type Account, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput, type Direction } from '../lib/amountInput'
import { parseDateInput, today } from '../lib/dateInput'
import { newId } from '../lib/newId'
import { useOffline } from '../offline/Offline'
import { discard, enter, hold, type Queued } from '../offline/queue'
import type { Unit } from '../schedules/model'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { errorText } from '../ui/errorText'
import { LogoPicker } from '../ui/LogoPicker'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { canEdit } from './actions'
import { categoryOrder, divide, flags, type Flags, unfinished, type Line, type Mode } from './entry'
import { AlikeHint } from './AlikeHint'
import { writtenDate } from './fields'
import { usePayees } from './PayeeField'
import { AmountHero, EntryMore, EntryOf, EntryRows, EntryWhat, SaveBar, TitlesEntry, RepeatRow } from './EntryParts'
import { accountToUse, amountRefusal, categoryToUse, entryBody, startAmount, startLines } from './entryValues'
import type { Saved, Written } from './ConflictDialog'
import { useTransfer } from './TransferForm'
import { useSides, type Sides, type Why } from './transferSides'
import { useOperationConflict, valuesOf, type Values } from './useOperationConflict'
import { useGone } from '../lib/useGone'
import { holdingQuery } from '../invest/queries'

const lastAccount = 'talent.account'

// With storage blocked, even reading `localStorage` throws.
export const remembered = () => {
  try {
    return localStorage.getItem(lastAccount)
  } catch {
    return null
  }
}

type Props = {
  /** The operation to change; without it, a new one. */
  initial?: Operation
  /** A new one that starts as this one, dated today. */
  copy?: Operation
  /** `copy` is a bill that was read: it does not say when to pay, so the day is asked. */
  bill?: boolean
  /** An entry that waits on the device, to correct it; `copy` holds what it says. */
  queued?: Queued
  /** Called when a new entry is kept on the device, to be sent later. */
  onQueued: () => void
  /** The account to start with. */
  account?: string
  /** The account to empty: opens on a transfer. */
  empty?: string
  /** The security to start with, on its account. */
  holding?: string
  /** Starts as one that comes back every month. */
  monthly?: boolean
  /** Called once a movement of securities is saved. */
  onTraded: () => void
  /** Called once the server has it. `newPayee` when the name was not known. */
  onSaved: (saved: Operation, newPayee: boolean, written: Written) => void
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
  // The account of a security that the address names.
  const held = useQuery({ ...holdingQuery(space.id, props.holding ?? ''), enabled: !!props.holding })
  // As first given: a later reading must neither take the form away nor move its version.
  const [initial] = useState(props.initial)
  const transfer = useSides(initial, accounts.data?.accounts)
  // Once shown, the form stays: a failed reload must not take away what is typed.
  // The usual categories are a comfort: without them the others come in their own order.
  if (!accounts.data || !categories.data || (!recent.data && !recent.isError) || transfer.pending || (props.holding && !held.data && !held.isError && !held.isPaused)) {
    return <Pending queries={[accounts, categories, ...transfer.queries]} />
  }
  return (
    <Form
      {...props}
      account={props.account ?? held.data?.account_id}
      initial={initial}
      sides={transfer.sides}
      why={transfer.why}
      accounts={accounts.data.accounts}
      categories={categories.data}
      recent={recent.data?.operations ?? []}
    />
  )
}

type FormProps = Props & { accounts: Account[]; categories: Category[]; recent: Operation[]; sides?: Sides; why?: Why }

function Form({ initial: given, copy, bill, queued: correcting, onQueued, account: asGiven, empty, holding, monthly, onTraded, onSaved, accounts, categories, recent, sides: found, why: reason }: FormProps) {
  // As the person saw it: a later reading would pass their change for one made on it, and overwrite the other.
  const [initial] = useState(given)
  const [sides] = useState(found)
  const [why] = useState(reason)
  // What the fields start with.
  const [source] = useState(initial ?? copy)
  const [entry] = useState(correcting)
  const queuedAs = useRef(entry && { id: entry.id, rev: entry.rev })
  const { t, i18n } = useTranslation()
  const { me, space } = useSession()
  const offline = useOffline()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const form = useRef<HTMLFormElement>(null)
  const toast = useToast()
  const whyId = useId()
  useKeyboardInset(form)
  // The screen may be left while the server has not answered.
  const gone = useGone()

  const side = initial?.transfer
  const usable = accounts.filter(
    (a) => a.id === initial?.account_id || (canEdit(a) && (!initial || a.currency === initial.amount.currency)),
  )
  const [emptied] = useState(() => usable.find((a) => a.id === empty))
  // A debt that no account of its currency can fill: what it is, is what must arrive.
  const [elsewhere] = useState(
    () => !!emptied?.balance?.amount.startsWith('-') && !usable.some((a) => a.id !== emptied.id && a.currency === emptied.currency),
  )
  const [ordered] = useState(() => categoryOrder(categories, recent))

  const [opened] = useState(today)
  // The same id: what may have been saved is not entered twice. A deleted one cannot come back.
  const [id] = useState(() => (entry && entry.refused !== 'gone' ? entry.id : newId()))
  // Kept for after the sign-in while the form says to sign in: closing the form gives it up.
  const abandoned = useRef<string>(undefined)
  useEffect(
    () => () => {
      if (abandoned.current) void discard(abandoned.current)
    },
    [],
  )
  // Its own while the form is open: no other sending takes it. A corrected one is held by the screen.
  useEffect(() => (initial || id === entry?.id ? undefined : hold(id)), [id])
  const startWay: Direction =
    source?.amount && !source.amount.amount.startsWith('-') && /[1-9]/.test(source.amount.amount) ? 'income' : 'expense'
  const [kind, setKind] = useState<Direction | 'transfer'>(() => (emptied || sides ? 'transfer' : startWay))
  const direction: Direction = kind === 'income' ? 'income' : 'expense'
  const [amountText, setAmount] = useState(() => startAmount(elsewhere, emptied, sides, source, i18n.language))
  const [dateText, setDateText] = useState(() => {
    if (bill) return copy?.operated_on ? writtenDate(copy.operated_on) : ''
    return writtenDate(initial?.operated_on ?? initial?.booked_on ?? entry?.input.operated_on ?? opened)
  })
  const [payee, setPayee] = useState(source?.payee ?? '')
  const [chosenAccount, setAccount] = useState(
    () => initial?.account_id ?? entry?.input.account_id ?? usable.find((a) => a.id === (source?.account_id ?? asGiven))?.id,
  )
  // Undefined: not chosen, a known payee may propose. A null id: no category, by choice.
  const [chosen, setChosen] = useState<{ id: string | null; way: Direction } | undefined>(
    // No line says nothing of the category: a bill has none, and the payee may then propose.
    source?.splits.length ? { id: source.splits.find((s) => s.kind === 'category')?.category_id ?? null, way: startWay } : undefined,
  )
  const setCategory = (id: string | null) => setChosen({ id, way: direction })
  const [note, setNote] = useState(source?.note ?? '')
  const [project, setProject] = useState(copy?.project_id ?? '')
  const [valueOn, setValueOn] = useState(initial?.value_on ?? entry?.input.value_on ?? '')
  const [repeat, setRepeat] = useState<Unit | ''>(monthly ? 'month' : '')
  // Undefined: each line keeps its own.
  const [flagged, setFlagged] = useState<Required<Flags>>()
  const own = (source ?? (entry && { splits: entry.input.splits ?? [] }))?.splits ?? []
  // What the list of « Plus » shows of them, and so what lines made here take.
  const marks = flags({ excluded: own.some((s) => s.excluded), budget_shift: own.find((s) => s.budget_shift)?.budget_shift })
  const [mode, setMode] = useState<Mode>('amounts')
  const [lines, setLines] = useState<Line[] | undefined>(() => startLines(source, side, i18n.language))
  const [asked, setAsked] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [waiting, setWaiting] = useState(false)
  const [logoFor, setLogoFor] = useState<string>()

  const payees = usePayees(space.id, payee)
  const { known, suggestions, guess } = payees
  const proposed = usable.some((a) => a.id === known?.account_id) ? known!.account_id : undefined
  const stored = remembered()
  // A waiting entry whose account is out of reach takes no other by itself.
  const lost = !!entry && !usable.some((a) => a.id === chosenAccount)
  const accountId = accountToUse(lost, chosenAccount, proposed, stored, usable)
  const account = usable.find((a) => a.id === accountId)
  // What one does with an account of securities: movements of securities first, or money as with any other.
  // Without network it starts on money, which can be typed at once.
  const [of, setOf] = useState<'titles' | 'money'>(() => (copy || empty || offline ? 'money' : 'titles'))
  // Kept here: a look at money, or another account, loses nothing of a movement.
  const [quantity, setQuantity] = useState('')
  const [fee, setFee] = useState('')
  // An account that a payee proposes while its name is typed does not take the form away.
  const invest = !initial && !entry && account?.type === 'invest' && !(chosenAccount === undefined && proposed)
  const chooseAccount = (id: string) => {
    setAccount(id)
    setOf(offline ? 'money' : 'titles')
  }
  const currency = account?.currency ?? entry?.input.amount.currency ?? 'CHF'
  const categoryId = categoryToUse(categories, known, guess, chosen, direction)
  const category = categories.find((c) => c.id === categoryId)

  /** A conflict settled from its own screen. */
  function settled({ operation, written }: Saved) {
    void refresh()
    onSaved(operation, false, written)
  }

  const transfer = useTransfer({
    // The other side of a correction may be in another currency.
    accounts: sides ? accounts : usable,
    sides,
    done: settled,
    categories,
    // The transfer side needs one even while the entry itself has none chosen.
    first: accountId || (usable[0]?.id ?? ''),
    empty: emptied,
    elsewhere,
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
  // A refund marked on the operation holds in its own direction only.
  const current = direction === startWay ? lines : lines?.map((l) => ({ ...l, refund: undefined }))
  const division = current && divide(current, mode, amount, direction, senses)

  // What would be written, when all of it can be read.
  const body = () => entryBody({ source, side, amount, date, account, division, direction, startWay, categoryId, senses, marks, flagged, valueOn, payee, note })
  const [before] = useState(() => (initial ? body() : undefined))

  const conflict = useOperationConflict({ initial, accounts, categories, wanted: body, done: settled })

  async function change(wanted: NonNullable<ReturnType<typeof body>>): Promise<Saved | undefined> {
    // Only what changed: the server refuses some fields by their presence alone.
    const changed: Partial<Values> = Object.fromEntries(
      Object.entries(wanted).filter(([key, value]) => JSON.stringify(value) !== JSON.stringify(before?.[key as keyof typeof wanted])),
    )
    if (Object.keys(changed).length === 0) return { operation: initial!, written: 'none' }
    return conflict.save(initial!, { ...valuesOf(initial!), ...changed }, async () => {
      const { data } = await api.PATCH('/spaces/{space}/operations/{id}', {
        params: { path: { space: space.id, id: initial!.id } },
        body: { ...changed, version: initial!.version },
      })
      return data!
    })
  }

  async function save() {
    try {
      await send()
    } catch (failure) {
      if (gone.current) toast({ message: t('notSaved', { error: errorText(t, failure) }) })
      throw failure
    }
  }

  async function send() {
    let saved: Saved | undefined
    if (kind === 'transfer') {
      saved = await transfer.save()
    } else {
      const wanted = body()
      if (!wanted) return
      if (initial) saved = await change(wanted)
      else {
        try {
          const data = await enter(me.id, space.id, { id, ...wanted, ...(project && { project_id: project }) }, queuedAs.current)
          if (data) saved = { operation: data, written: 'yes' }
        } catch (error) {
          if (!entry && error instanceof ApiError && error.code === 'unauthenticated') {
            // Left before the answer: given up at once, as closing the form afterwards would.
            if (gone.current) void discard(id)
            else abandoned.current = id
          }
          throw error
        }
        abandoned.current = undefined
      }
      try {
        localStorage.setItem(lastAccount, wanted.account_id)
      } catch {
        // Not remembered.
      }
      if (!initial && !saved) {
        // The queue keeps the entry alone: said, or the repetition would be lost without a word.
        toast({ message: [t('keptForLater'), ...(repeat ? [t('notRepeated')] : [])].join(' ') })
        if (!gone.current) onQueued()
        return
      }
    }
    if (!saved) return
    const { operation, written } = saved
    // The entry is the first occurrence; the series goes on from it.
    if (repeat && !initial && (kind !== 'transfer' || monthly)) {
      try {
        await api.POST('/spaces/{space}/schedules', {
          params: { path: { space: space.id } },
          body: { id: newId(), from_operation: operation.id, every: 1, unit: repeat },
        })
      } catch (failure) {
        toast({ message: t('repeatFailed', { error: errorText(t, failure) }) })
      }
    }
    void refresh()
    onSaved(operation, kind !== 'transfer' && !known && !!operation.payee_id && !operation.logo, written)
  }

  function submit() {
    setAsked(true)
    setAttempt((n) => n + 1)
    if (busy || waiting) return
    // What the payee proposes is on its way: saving now would leave it out without a word.
    const proposing = kind !== 'transfer' && !side && !lines && !known && payees.pending && (!chosen || !chosenAccount)
    if (proposing) setWaiting(true)
    else void run(save)
  }

  useEffect(() => {
    if (!waiting || payees.pending) return
    setWaiting(false)
    // It did not come: said, and the next press is the person's own choice.
    void run(payees.error ? () => Promise.reject(payees.error) : save)
  }, [waiting, payees.pending])

  // After the render that marks them.
  useEffect(() => {
    if (attempt) form.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
  }, [attempt])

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

  const choice = invest && <EntryOf value={of} onChange={setOf} />
  if (invest && of === 'titles') {
    return (
      <TitlesEntry
        choice={choice}
        usable={usable}
        accountId={accountId}
        chooseAccount={chooseAccount}
        account={account}
        holding={holding}
        shared={{ amount: amountText, setAmount, day: date ?? '', setDay: (iso) => setDateText(iso ? writtenDate(iso) : ''), quantity, setQuantity, fee, setFee }}
        onTraded={onTraded}
      />
    )
  }

  const refusal = amountRefusal(t, kind === 'transfer', transfer.amountError, unfinished(amountText), asked, parsed, amountText, currency)
  const sentAmount = kind === 'transfer' ? parseAmountInput(amountText, transfer.currency, 'income') : parsed
  const shown = 'error' in sentAmount ? undefined : sentAmount.amount
  const locked = !sides && side && (initial!.splits.length > 1 || !!why)
  const blocked = kind !== 'transfer' && !!division && !division.splits
  const lonely = kind === 'transfer' && !sides && usable.length < 2
  const reused = !initial && error instanceof ApiError && error.code === 'id_reused'
  const adjustment = source?.splits.length === 1 && source.splits[0].kind === 'adjustment'
  const counterpart =
    side && (side.counterpart === 'not_shared' ? t('notShared') : side.counterpart === 'awaited' ? t('awaited') : accounts.find((a) => a.id === side.counterpart)?.name)

  return (
    <>
      <form
        ref={form}
        className="entry-form"
        noValidate
        onKeyDown={(event) => {
          if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey)) return
          event.preventDefault()
          form.current?.requestSubmit()
        }}
        onSubmit={(event) => {
          event.preventDefault()
          if (!blocked) submit()
        }}
      >
        <AmountHero
          choice={choice}
          side={side}
          initial={initial}
          entry={entry}
          offline={offline}
          kind={kind}
          onKind={(value) => {
            setKind(value)
            setAsked(false)
          }}
          amountText={amountText}
          setAmount={setAmount}
          locked={locked}
          refusal={refusal}
          shown={shown}
          currency={kind === 'transfer' ? transfer.currency : currency}
        >
          {kind !== 'transfer' && !side && (
            <AlikeHint
              entry={!offline && amount && date && account ? { account: account.id, amount, date } : undefined}
              // The id of this form: what it has just saved is not said to be there already.
              except={[initial?.id, id]}
              usual={known?.usual}
            />
          )}
        </AmountHero>
        <div className="entry-body">
          {why && !sides && <p className="card">{t(why === 'verified' ? 'amountVerified' : 'amountHidden')}</p>}
          {locked && !why && <p className="card">{t('amountSplit')}</p>}
          {kind === 'transfer' ? (
            <div className="columns wide">
              {transfer.body}
              {/* Asked for from the schedules: a transfer that comes back is one too. */}
              {monthly && !offline && <RepeatRow value={repeat} onChange={setRepeat} />}
            </div>
          ) : (
            <div className="columns">
              <div className="stack">
                <EntryWhat
                  side={side}
                  direction={direction}
                  counterpart={counterpart}
                  account={account}
                  payee={payee}
                  setPayee={setPayee}
                  known={known}
                  suggestions={suggestions}
                  category={category}
                  setLogoFor={setLogoFor}
                  adjustment={adjustment}
                  lines={lines}
                  setLines={setLines}
                  ordered={ordered}
                  categoryId={categoryId}
                  setCategory={setCategory}
                  division={division}
                  mode={mode}
                  setMode={setMode}
                  categories={categories}
                  amount={amount}
                  asked={asked}
                />
              </div>
              <div className="stack">
                <EntryRows
                  side={side}
                  initial={initial}
                  entry={entry}
                  offline={offline}
                  usable={usable}
                  accountId={accountId}
                  chooseAccount={chooseAccount}
                  account={account}
                  lost={lost}
                  whyId={whyId}
                  bill={bill}
                  dateText={dateText}
                  setDateText={setDateText}
                  opened={opened}
                  asked={asked}
                  date={date}
                  lines={lines}
                  setLines={setLines}
                  setMode={setMode}
                  adjustment={adjustment}
                  categoryId={categoryId}
                  marks={marks}
                  repeat={repeat}
                  setRepeat={setRepeat}
                />
                <EntryMore
                  note={note}
                  setNote={setNote}
                  valueOn={valueOn}
                  setValueOn={setValueOn}
                  adjustment={adjustment}
                  flagged={flagged}
                  setFlagged={setFlagged}
                  marks={marks}
                  project={initial ? undefined : project}
                  setProject={setProject}
                  currency={currency}
                />
              </div>
            </div>
          )}
        </div>
        <SaveBar
          reused={reused}
          savedId={kind === 'transfer' ? transfer.outId : id}
          error={error}
          lonely={lonely}
          lost={lost}
          blocked={blocked}
          pending={busy || waiting}
          whyId={whyId}
          label={t(kind === 'transfer' && !initial ? 'saveTransfer' : 'save')}
        />
      </form>
      {conflict.dialog}
      {transfer.dialog}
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
