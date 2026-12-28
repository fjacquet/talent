// One form for every movement, which asks only what its kind needs. Enter saves.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams, useSearchParams } from 'react-router'
import { useOpening } from '../accounts/BeforeOpening'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { accountsQuery, useRefresh, useRenewing, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { newId } from '../lib/newId'
import { canEdit } from '../operations/actions'
import { useUndo } from '../operations/UndoDialog'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { decimalText, parseDecimal, proposed, readAs } from './format'
import { holdingQuery, portfolioQuery, type Kind, type Position, type Trade } from './queries'
import { Money } from '../ui/Money'

const securityKinds: Kind[] = ['buy', 'sell', 'dividend', 'split', 'in', 'out']
const cryptoKinds: Kind[] = ['buy', 'sell', 'swap', 'reward', 'fee', 'dividend', 'split', 'in', 'out']
const lastHolding = (account: string) => `talent.holding.${account}`

export function TradeScreen() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id = '', trade } = useParams()
  const [search] = useSearchParams()
  const accounts = useQuery(accountsQuery(space.id))
  const positions = useQuery(portfolioQuery(space.id, id))
  // Only an edit needs the movement as it is.
  const holding = useQuery({ ...holdingQuery(space.id, search.get('holding') ?? ''), enabled: !!trade })
  const account = accounts.data?.accounts.find((a) => a.id === id)
  // As first read for this visit, never as it was left: the form keeps it, whatever is read later.
  const fresh = holding.isFetchedAfterMount && !holding.error
  const current = fresh ? holding.data?.trades.find((x) => x.id === trade) : undefined
  const [opened, setOpened] = useState<Trade>()
  if (current && opened?.id !== current.id) setOpened(current)
  const shown = opened?.id === trade ? opened : undefined
  if (accounts.data && !canEdit(account)) return <Navigate to="/accounts" replace />
  if (positions.data && !positions.data.length) return <Navigate to={`/accounts/${id}`} replace />
  // Deleted while it was being edited: the form stays, and the refused save says why.
  if (trade && fresh && !current && !shown) return <Navigate to={`/accounts/${id}`} replace />
  const ready = account && positions.data && (!trade || shown)
  return (
    <Page title={t(trade ? 'editTrade' : 'newTrade')}>
      {ready ? (
        <TradeFields key={shown?.id ?? 'new'} account={account} positions={positions.data!} trade={shown} />
      ) : (
        // What was read before this visit is not shown: a failed reading says so instead.
        <Pending queries={trade ? [accounts, positions, fresh ? holding : { ...holding, data: undefined }] : [accounts, positions]} />
      )}
    </Page>
  )
}

/** What the entry screen holds of the form, so that a change of account keeps it: the text of the amount, in
 * the currency of the account, and the day, ISO. */
export type Shared = {
  amount: string
  setAmount: (text: string) => void
  day: string
  setDay: (iso: string) => void
  quantity: string
  setQuantity: (text: string) => void
  fee: string
  setFee: (text: string) => void
}

type Props = {
  account: Account
  positions: Position[]
  trade?: Trade
  /** The security to start with. */
  holding?: string
  /** In the entry screen: what it holds, where to go once saved, and how a security is added. */
  embedded?: { shared: Shared; onSaved: () => void; onNew: () => void }
}

export function TradeFields({ account, positions, trade, holding: asked, embedded }: Props) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const renewing = useRenewing()
  const toast = useToast()
  const undo = useUndo()
  const [search] = useSearchParams()
  const { busy, error, run } = useAction()
  const written = (value?: string) => (value ? (i18n.language === 'fr' ? value.replace('.', ',') : value) : '')
  const given = (m?: { amount: string }) => (m && /[1-9]/.test(m.amount) ? written(m.amount) : '')
  const [holdingId, setHolding] = useState(() => {
    const known = (value: string | null) => positions.find((p) => p.id === value)?.id
    return trade?.holding_id ?? known(asked ?? search.get('holding')) ?? known(localStorage.getItem(lastHolding(account.id))) ?? positions[0].id
  })
  const holding = positions.find((p) => p.id === holdingId)!
  const currency = holding.currency
  // A split that the source announced comes filled in by the address.
  const announced = (name: string) => (!trade && search.get('kind') === 'split' ? (search.get(name) ?? undefined) : undefined)
  const [kind, setKind] = useState<Kind>(trade?.kind ?? (announced('kind') as Kind | undefined) ?? 'buy')
  const [ownDay, setOwnDay] = useState(() => search.get('day') ?? trade?.day ?? today())
  const shared = embedded?.shared
  const [day, setDay] = shared ? [shared.day, shared.setDay] : [ownDay, setOwnDay]
  const [ownQuantity, setOwnQuantity] = useState(written(trade?.kind === 'dividend' ? '' : (trade?.quantity ?? announced('quantity'))))
  const [quantity, setQuantity] = shared ? [shared.quantity, shared.setQuantity] : [ownQuantity, setOwnQuantity]
  const [per, setPer] = useState(written(trade?.per ?? announced('per')) || '1')
  // Shown even when zero: a position brought in at no cost is edited without typing it again.
  const [ownAmount, setOwnAmount] = useState(written(trade?.amount.amount))
  const [ownFee, setOwnFee] = useState(given(trade?.fee))
  const [fee, setFee] = shared ? [shared.fee, shared.setFee] : [ownFee, setOwnFee]
  const [ownPaid, setOwnPaid] = useState(written(trade?.money?.amount.replace('-', '')))
  // What was typed before is money of the account: the amount, or what was paid for a security of another currency.
  const same = currency === account.currency
  const [amount, setAmount] = shared && same ? [shared.amount, shared.setAmount] : [ownAmount, setOwnAmount]
  const [paid, setPaid] = shared && !same ? [shared.amount, shared.setAmount] : [ownPaid, setOwnPaid]
  const [to, setTo] = useState('')
  const [toQuantity, setToQuantity] = useState('')
  // One id for this form: pressed again after a lost answer, it enters nothing twice.
  const [id] = useState(newId)
  const form = useRef<HTMLFormElement>(null)
  // A new movement is typed at once: after the page has given the focus to its title.
  useEffect(() => {
    if (trade) return
    const frame = requestAnimationFrame(() => {
      // Never away from a field that was reached meanwhile.
      if (!form.current?.contains(document.activeElement)) form.current?.querySelector<HTMLInputElement>('input[inputmode="decimal"]')?.focus()
    })
    return () => cancelAnimationFrame(frame)
  }, [trade])

  const others = positions.filter((p) => p.id !== holding.id && p.nature === 'crypto' && p.currency === currency)
  const kinds = (holding.nature === 'crypto' ? cryptoKinds : securityKinds).filter((k) => k !== 'swap' || (!trade && others.length > 0))
  const cash = kind === 'buy' || kind === 'sell' || kind === 'dividend'
  const priced = cash || kind === 'in' || kind === 'swap'
  const foreign = cash && currency !== account.currency
  const typed = parseDecimal(quantity)
  // Proposed, never written unless taken.
  const proposal = kind === 'buy' || kind === 'sell' || kind === 'swap' ? proposed(typed, holding, day) : undefined
  const asRead = (text: string) => {
    const value = readAs(text)
    return value === undefined ? undefined : t('readAs', { value: decimalText(value, i18n.language) })
  }

  /** The amount typed, when it can be read. */
  const read = (text: string, code: string) => {
    const parsed = parseAmountInput(text, code, 'income')
    return 'error' in parsed ? undefined : parsed.amount
  }
  const validAmount = (code: string) => (text: string) => {
    if (!text) return true
    const parsed = parseAmountInput(text, code, 'income')
    return 'error' in parsed ? amountError(t, parsed.error, text, code) : true
  }
  const validDecimal = (text: string) => (parseDecimal(text) ? true : t('decimalUnreadable'))

  // For a new movement alone: a change of one moves no account.
  const opening = useOpening(
    account,
    trade ? '' : day,
    { kind, amount: read(amount, currency)?.amount, fee: read(fee, currency)?.amount, foreign: currency !== account.currency, paid: read(paid, account.currency)?.amount },
  )

  async function save() {
    if (opening.blocked) return
    const body = {
      holding_id: holding.id,
      day,
      kind,
      ...(kind !== 'dividend' && { quantity: typed ?? '' }),
      ...(kind === 'split' && { per: parseDecimal(per) ?? '' }),
      ...(priced && { amount: read(amount, currency) }),
      ...(cash && fee && { fee: read(fee, currency) }),
      ...(foreign && { money: read(paid, account.currency) }),
      ...(kind === 'swap' && { to_holding_id: to || others[0]?.id, to_quantity: parseDecimal(toQuantity) ?? '' }),
    }
    const path = { space: space.id }
    if (trade) await renewing(api.PUT('/spaces/{space}/trades/{id}', { params: { path: { ...path, id: trade.id } }, body: { ...body, id: trade.id, version: trade.version } }))
    else await api.POST('/spaces/{space}/trades', { params: { path }, body: { ...body, id, opening: opening.opening } })
    localStorage.setItem(lastHolding(account.id), holding.id)
    if (!embedded) navigate(`/holdings/${holding.id}`, { replace: true })
    toast({ message: t('saved'), action: { label: t('undo'), run: undo } })
    embedded?.onSaved()
    await refresh()
  }

  async function change(action: 'cancel' | 'restore' | 'delete') {
    const path = { space: space.id, id: trade!.id }
    const body = { version: trade!.version }
    await renewing<unknown>(
      action === 'delete'
        ? api.DELETE('/spaces/{space}/trades/{id}', { params: { path }, body })
        : api.POST('/spaces/{space}/trades/{id}/{action}', { params: { path: { ...path, action } }, body }),
    )
    navigate(`/holdings/${holding.id}`, { replace: true })
    toast({ message: t(action === 'delete' ? 'tradeDeleted' : 'saved'), action: { label: t('undo'), run: undo } })
    await refresh()
  }

  const decimal = { inputMode: 'decimal' as const, autoComplete: 'off' }
  // The two sides of a swap are not changed apart: it is deleted and entered again.
  const swapped = !!trade?.swap_id
  return (
    <>
      {!embedded && (
        <Link to={trade || search.get('holding') ? `/holdings/${holding.id}` : `/accounts/${account.id}`} className="back">
          <ChevronLeft aria-hidden="true" />
          {t('cancel')}
        </Link>
      )}
      {/* Where the chosen security stands, beside the entry on a computer. */}
      {embedded && (
        <aside className="card position-beside" aria-label={holding.name}>
          <h2>{holding.name}</h2>
          <dl className="facts">
            <div>
              <dt>{t('quantity')}</dt>
              <dd>{decimalText(holding.quantity, i18n.language)}</dd>
            </div>
            {holding.value && (
              <div>
                <dt>{t('marketValue')}</dt>
                <dd>
                  <Money value={holding.value.amount} currency={holding.value.currency} />
                </dd>
              </div>
            )}
            {holding.cost && (
              <div>
                <dt>{t('cost')}</dt>
                <dd>
                  <Money value={holding.cost.amount} currency={holding.cost.currency} />
                </dd>
              </div>
            )}
            {holding.unrealised && (
              <div>
                <dt>{t('unrealised')}</dt>
                <dd>
                  <Money value={holding.unrealised.amount} currency={holding.unrealised.currency} signed />
                </dd>
              </div>
            )}
          </dl>
        </aside>
      )}
      {!swapped && !trade?.cancelled && (
        <form
          ref={form}
          onSubmit={(event) => {
            event.preventDefault()
            void run(save)
          }}
        >
          <Card>
            <label className="field">
              <span>{t('holding')}</span>
              <select value={holding.id} disabled={!!trade} onChange={(event) => (event.target.value ? (setHolding(event.target.value), setKind('buy'), setTo('')) : embedded!.onNew())}>
                {positions.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} ({p.currency})
                  </option>
                ))}
                {embedded && <option value="">{t('newHoldingOption')}</option>}
              </select>
            </label>
            <label className="field">
              <span>{t('tradeKind')}</span>
              <select value={kind} disabled={!!trade} onChange={(event) => setKind(event.target.value as Kind)}>
                {kinds.map((k) => (
                  <option key={k} value={k}>
                    {t(`trade_${k}`)}
                  </option>
                ))}
              </select>
            </label>
            {kind !== 'dividend' && (
              <Field
                label={t(kind === 'split' ? 'splitNew' : kind === 'swap' ? 'swapGiven' : 'quantity')}
                hint={
                  [kind === 'sell' || kind === 'out' || kind === 'fee' ? t('heldNow', { quantity: decimalText(holding.quantity, i18n.language) }) : '', asRead(quantity)]
                    .filter(Boolean)
                    .join(' ') || undefined
                }
                value={quantity}
                onChange={setQuantity}
                isRequired
                validate={validDecimal}
                inputProps={decimal}
              />
            )}
            {kind === 'split' && <Field label={t('splitOld')} hint={[t('splitHint'), asRead(per)].filter(Boolean).join(' ')} value={per} onChange={setPer} isRequired validate={validDecimal} inputProps={decimal} />}
            {kind === 'swap' && (
              <>
                <label className="field">
                  <span>{t('swapFor')}</span>
                  <select value={to} onChange={(event) => setTo(event.target.value)}>
                    {others.map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                  </select>
                </label>
                <Field label={t('swapReceived')} hint={asRead(toQuantity)} value={toQuantity} onChange={setToQuantity} isRequired validate={validDecimal} inputProps={decimal} />
              </>
            )}
            {priced && (
              <>
                <Field
                  label={t(`amountOf_${kind}`, { currency })}
                  value={amount}
                  onChange={setAmount}
                  isRequired
                  validate={validAmount(currency)}
                  inputProps={decimal}
                />
                {proposal && (
                  <Button variant="link" onPress={() => setAmount(written(proposal))}>
                    {t('atLastPrice', { amount: `${decimalText(proposal, i18n.language, 2)} ${currency}` })}
                  </Button>
                )}
              </>
            )}
            {cash && (
              <Field
                label={t(kind === 'dividend' ? 'taxWithheld' : 'tradeFee', { currency })}
                hint={t('optional')}
                value={fee}
                onChange={setFee}
                validate={validAmount(currency)}
                inputProps={decimal}
              />
            )}
            {foreign && (
              <Field
                label={t(kind === 'buy' ? 'paidIn' : 'receivedIn', { currency: account.currency })}
                value={paid}
                onChange={setPaid}
                isRequired
                validate={validAmount(account.currency)}
                inputProps={decimal}
              />
            )}
            <Field label={t('date')} value={day} onChange={setDay} isRequired inputProps={{ type: 'date' }} />
            {opening.node}
            <ErrorMessage error={error} />
            <Button variant="primary" type="submit" isPending={busy}>
              {t('save')}
            </Button>
          </Card>
        </form>
      )}
      {swapped && <p className="card">{t('swapFrozen')}</p>}
      {trade && (
        <>
          {(swapped || trade.cancelled) && <ErrorMessage error={error} />}
          <div className="actions">
            <Button isDisabled={busy} onPress={() => void run(() => change(trade.cancelled ? 'restore' : 'cancel'))}>
              {t(trade.cancelled ? 'restore' : 'markCancelled')}
            </Button>
            <Button variant="link" className="danger" isDisabled={busy} onPress={() => void run(() => change('delete'))}>
              {t('delete')}
            </Button>
          </div>
        </>
      )}
    </>
  )
}
