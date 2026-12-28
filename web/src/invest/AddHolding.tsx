// Adding a security or a crypto: a symbol or an ISIN, one of the listings found, and what is held of it.
// The form by hand takes over when no listing can be had.
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BeforeOpening } from '../accounts/BeforeOpening'
import { amountError } from '../accounts/fields'
import { api, ApiError } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { newId } from '../lib/newId'
import { currencies } from '../money/money'
import { typed, writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { atPrice, decimalText, parseDecimal, readAs } from './format'
import type { Position } from './queries'
import { Listings, refreshWithCloses, type Candidate } from './Quotes'

/** What the form by hand starts with, and why it is there. */
type ByHandFrom = { symbol?: string; isin?: string; why?: string }

type Props = {
  account: Account
  positions: Position[]
  onClose: () => void
  /** From « + »: a purchase is the first choice, what was typed comes along, and the entry screen is told what
   * was added and whether money or units were written. */
  entry?: { day: string; amount: string; onAdded: (holding: string, written: boolean) => void }
}

export function AddHolding({ account, positions, onClose, entry }: Props) {
  const { t } = useTranslation()
  // Quotes that are off are told by any position; without one, by the answer to the search.
  const [hand, setHand] = useState<ByHandFrom | undefined>(positions.length > 0 && !positions[0].quotes_on ? {} : undefined)
  return (
    <Dialog title={t('newHolding')} onClose={onClose}>
      {hand ? (
        <ByHand account={account} from={hand} onClose={onClose} onAdded={entry && ((id) => entry.onAdded(id, false))} />
      ) : (
        <BySymbol account={account} positions={positions} onByHand={setHand} onClose={onClose} entry={entry} />
      )}
    </Dialog>
  )
}

const isinPattern = /^[A-Z]{2}[A-Z0-9]{9}[0-9]$/

/** What was typed, read as a symbol or an ISIN. */
function reading(query: string) {
  const symbol = query.trim().toUpperCase()
  const compact = symbol.replace(/\s/g, '')
  return isinPattern.test(compact) ? { isin: compact, symbol: '' } : { isin: '', symbol }
}

// One identity: a new callback at each render would take the focus back at each key.
const focusOnMount = (element: HTMLElement | null) => element?.focus()

function BySymbol({ account, positions, onByHand, onClose, entry }: Props & { onByHand: (from: ByHandFrom) => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const search = useAction()
  const pricing = useAction()
  const { busy, error, run } = useAction()
  const [query, setQuery] = useState('')
  const [found, setFound] = useState<{ isin: string; candidates: Candidate[] }>()
  const [chosen, setChosen] = useState<Candidate>()
  const [quantity, setQuantity] = useState('')
  const [day, setDay] = useState(entry?.day ?? '')
  // Bought with this account, or held already: the money of the account moves in the first alone.
  const [how, setHow] = useState<'buy' | 'in'>(entry ? 'buy' : 'in')
  const [fee, setFee] = useState('')
  const [paid, setPaid] = useState(entry?.amount ?? '')
  const [cost, setCost] = useState(entry?.amount ?? '')
  /** The cost is the value of a day, taken from the button: it goes with what it was taken for. */
  const [taken, setTaken] = useState(false)
  /** The listing as it was on the day asked, once answered. */
  const [onDay, setOnDay] = useState<{ key: string; done?: boolean; listing?: Candidate }>()
  // Ids for each listing: pressed again after a lost answer, nothing is entered twice.
  const [ids] = useState(() => new Map<string, { holding: string; trade: string }>())
  const searching = useRef<AbortController>(undefined)
  const asking = useRef<AbortController>(undefined)
  useEffect(
    () => () => {
      searching.current?.abort()
      asking.current?.abort()
    },
    [],
  )

  const path = { space: space.id, id: account.id }

  const look = () => {
    const from = reading(query)
    const { isin } = from
    searching.current?.abort()
    asking.current?.abort()
    const { signal } = (searching.current = new AbortController())
    setFound(undefined)
    setChosen(undefined)
    setOnDay(undefined)
    // Its currency was that of the listing left behind: what was typed before is in the account's.
    setCost(entry?.amount ?? '')
    setTaken(false)
    const byHand = (why: string) => onByHand({ ...from, why })
    void search.run(async () => {
      try {
        const { data } = await api.POST('/spaces/{space}/accounts/{id}/quote-search', { params: { path }, body: { query: isin || from.symbol }, signal })
        if (!data!.candidates.length) return byHand(t('addNotFound'))
        setFound({ isin, candidates: data!.candidates })
      } catch (failure) {
        // Never settles: its end would say that the newer search is over.
        if (signal.aborted) return new Promise(() => {})
        if (failure instanceof ApiError && failure.status === 404) return byHand(t('addQuotesOff'))
        if (failure instanceof ApiError && failure.code === 'quotes_refused') return byHand(errorText(t, failure))
        throw failure
      }
    })
  }

  /** Asks the price of a listing on a day, once for each. */
  const ask = (symbol: string, on: string) => {
    const key = `${symbol} ${on}`
    if (!on || on > today() || onDay?.key === key) return
    asking.current?.abort()
    const { signal } = (asking.current = new AbortController())
    setOnDay({ key })
    void pricing.run(async () => {
      try {
        const { data } = await api.POST('/spaces/{space}/accounts/{id}/quote-search', { params: { path }, body: { query: symbol, day: on }, signal })
        setOnDay({ key, done: true, listing: data!.candidates.find((c) => c.symbol === symbol) })
      } catch (failure) {
        if (signal.aborted) return
        setOnDay(undefined)
        throw failure
      }
    })
  }

  // The same listing, else the same ISIN, is one position. Never the one that this dialog is creating.
  const mine = [...ids.values()].map((i) => i.holding)
  const held = positions.filter((p) => !mine.includes(p.id))
  const holdingOf = (c: Candidate) => held.find((p) => p.quote_symbol === c.symbol) ?? held.find((p) => !!found?.isin && p.isin === found.isin)
  const target = chosen && holdingOf(chosen)
  const currency = target?.currency ?? chosen?.currency ?? account.currency
  const units = parseDecimal(quantity)
  const asked = chosen && onDay?.key === `${chosen.symbol} ${day}` ? onDay : undefined
  const listing = asked?.listing
  const proposal = units && listing?.price && !listing.split && listing.currency === currency ? atPrice(units, listing.price, currency) : undefined
  const early = !!quantity && !!day && !!account.opening_date && day < account.opening_date
  const dropTaken = () => {
    if (!taken) return
    setCost('')
    setTaken(false)
  }

  const foreign = how === 'buy' && currency !== account.currency
  const read = (text: string, code: string) => {
    const parsed = parseAmountInput(text, code, 'income')
    return 'error' in parsed ? undefined : parsed.amount
  }
  const validAmount = (code: string) => (text: string) => {
    if (!text) return true
    const parsed = parseAmountInput(text, code, 'income')
    return 'error' in parsed ? amountError(t, parsed.error, text, code) : true
  }

  async function save(c: Candidate) {
    if (early) return
    let made = ids.get(c.symbol)
    if (!made) ids.set(c.symbol, (made = { holding: newId(), trade: newId() }))
    const id = target?.id ?? made.holding
    try {
      if (!target) {
        await api.POST('/spaces/{space}/holdings', {
          params: { path: { space: space.id } },
          body: {
            id,
            account_id: account.id,
            name: (c.name || c.symbol).slice(0, 100),
            symbol: c.nature === 'crypto' ? c.symbol.split('-')[0] : c.symbol,
            isin: found!.isin,
            nature: c.nature!,
            currency: c.currency,
          },
        })
      }
      if (quantity) {
        const body = {
          id: made.trade,
          holding_id: id,
          day,
          kind: how,
          quantity: units ?? '',
          amount: read(cost, currency),
          ...(how === 'buy' && fee && { fee: read(fee, currency) }),
          ...(foreign && { money: read(paid, account.currency) }),
        }
        try {
          await api.POST('/spaces/{space}/trades', { params: { path: { space: space.id } }, body })
        } catch (failure) {
          if (!(failure instanceof ApiError && failure.code === 'id_reused')) throw failure
          // Written before, its answer lost, and the form changed since: that movement is corrected.
          const { data } = await api.GET('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id } } })
          const written = data!.trades.find((x) => x.id === made.trade)
          // Changed since, by someone: theirs stays.
          if (written?.version !== 1) throw failure
          const path = { space: space.id, id: made.trade }
          if (written.kind === how) await api.PUT('/spaces/{space}/trades/{id}', { params: { path }, body: { ...body, version: written.version } })
          else {
            // A movement keeps its kind: the one written the other way is replaced.
            await api.DELETE('/spaces/{space}/trades/{id}', { params: { path }, body: { version: written.version } })
            made.trade = newId()
            await api.POST('/spaces/{space}/trades', { params: { path: { space: space.id } }, body: { ...body, id: made.trade } })
          }
        }
      }
      // After the movement: the server then reads the closes back to it.
      // A holding kept in another currency is left without a listing: it is chosen on its page, seen.
      if (!target || (!target.quote_symbol && target.currency === c.currency)) {
        await api.PATCH('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id } }, body: { quote_symbol: c.symbol } })
      }
      if (entry) {
        // The form that follows needs the new security in its list.
        if (!quantity) await refresh()
        entry.onAdded(id, !!quantity)
      } else onClose()
      await refreshWithCloses(refresh)
    } catch (failure) {
      // What was written before the failure shows on the page.
      void refresh()
      throw failure
    }
  }

  const decimal = { inputMode: 'decimal' as const, autoComplete: 'off' }
  return (
    <>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          look()
        }}
      >
        <Field label={t('addQuery')} value={query} onChange={setQuery} isRequired maxLength={31} autoComplete="off" inputProps={{ autoCapitalize: 'characters', spellCheck: false }} />
        <Button type="submit" isPending={search.busy}>
          {t('quoteSearch')}
        </Button>
      </form>
      <div role="status">{search.busy && <p className="hint">{t('quoteSearching')}</p>}</div>
      <ErrorMessage error={search.error} />
      {found && (
        <>
          <p className="hint">{t('quotesSource')}</p>
          <Listings
            candidates={found.candidates}
            chosen={chosen?.symbol ?? ''}
            disabled={busy}
            onChoose={(c) => {
              // A cost typed in one currency means nothing in another.
              const next = holdingOf(c)?.currency ?? c.currency
              if (next !== currency) setCost(next === account.currency ? (entry?.amount ?? '') : '')
              dropTaken()
              setChosen(c)
              ask(c.symbol, day)
            }}
          />
          <p className="hint">{t('addOther')}</p>
        </>
      )}
      {chosen && (
        <form
          onSubmit={(event) => {
            event.preventDefault()
            void run(() => save(chosen))
          }}
        >
          {target && <p role="status">{t('addToHeld', { name: target.name })}</p>}
          <fieldset className="how-choices">
            <legend className="sr-only">{t('addHow')}</legend>
            {(['buy', 'in'] as const).map((value) => (
              <label key={value}>
                <input type="radio" name="how" checked={how === value} onChange={() => setHow(value)} />
                {t(value === 'buy' ? 'addHowBuy' : 'addHowHeld')}
              </label>
            ))}
          </fieldset>
          <Field
            label={t('quantity')}
            hint={[readAs(quantity) && t('readAs', { value: decimalText(readAs(quantity)!, i18n.language) }), how === 'in' && t('addCashStays')].filter(Boolean).join(' ') || undefined}
            value={quantity}
            onChange={(value) => {
              setQuantity(value)
              dropTaken()
            }}
            // Without one, a new holding has no movement; there is nothing to add to one that is there.
            isRequired={how === 'buy' || !!target}
            validate={(text) => {
              if (!text) return true
              const read = parseDecimal(text)
              if (!read) return t('decimalUnreadable')
              return /[1-9]/.test(read) || t('addQuantityZero')
            }}
            inputProps={decimal}
          />
          <Field label={t('addSince')} value={day} onChange={(value) => {
            setDay(value)
            dropTaken()
          }} onBlur={() => ask(chosen.symbol, day)} isRequired={!!quantity} inputProps={{ type: 'date', max: today() }} />
          <Field
            label={t(`amountOf_${how}`, { currency })}
            value={cost}
            onChange={(value) => {
              setCost(value)
              setTaken(false)
            }}
            isRequired={!!quantity}
            validate={validAmount(currency)}
            inputProps={decimal}
          />
          {how === 'buy' && <Field label={t('tradeFee', { currency })} hint={t('optional')} value={fee} onChange={setFee} validate={validAmount(currency)} inputProps={decimal} />}
          {foreign && <Field label={t('paidIn', { currency: account.currency })} value={paid} onChange={setPaid} isRequired validate={validAmount(account.currency)} inputProps={decimal} />}
          <div role="status">
            {asked && !asked.done && <p className="hint">{t('addPricing')}</p>}
            {listing?.split && <p>{t('addSplit')}</p>}
          </div>
          {proposal && (
            <Button
              variant="link"
              onPress={() => {
                setCost(typed(proposal, i18n.language))
                setTaken(true)
              }}
            >
              {t(listing!.day === day ? 'addAtDay' : 'addAtEarlier', {
                day: writtenDate(listing!.day ?? day),
                amount: `${decimalText(proposal, i18n.language, 2)} ${currency}`,
              })}
            </Button>
          )}
          <ErrorMessage error={pricing.error} />
          <BeforeOpening
            account={account}
            day={quantity ? day : ''}
            entry={{ kind: how, amount: read(cost, currency)?.amount, fee: read(fee, currency)?.amount, foreign: currency !== account.currency, paid: read(paid, account.currency)?.amount }}
            onLeave={onClose}
          />
          <ErrorMessage error={error} />
          <Button variant="primary" type="submit" isPending={busy}>
            {t('save')}
          </Button>
        </form>
      )}
      <Button variant="link" isDisabled={busy} onPress={() => onByHand(reading(query))}>
        {t('addByHand')}
      </Button>
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </>
  )
}

function ByHand({ account, from, onClose, onAdded }: { account: Account; from: ByHandFrom; onClose: () => void; onAdded?: (holding: string) => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [id] = useState(newId)
  const [name, setName] = useState('')
  const [symbol, setSymbol] = useState(from.symbol ?? '')
  const [isin, setIsin] = useState(from.isin ?? '')
  const [nature, setNature] = useState<components['schemas']['Position']['nature']>('security')
  const [currency, setCurrency] = useState(account.currency)
  const refused = (field: string) => (error instanceof ApiError && error.field === field ? t('error_invalid_request') : undefined)
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        void run(async () => {
          await api.POST('/spaces/{space}/holdings', {
            params: { path: { space: space.id } },
            body: { id, account_id: account.id, name, symbol, isin, nature, currency },
          })
          if (onAdded) {
            await refresh()
            onAdded(id)
          } else {
            onClose()
            await refresh()
          }
        })
      }}
    >
      {/* Taking the place of the search, it is where the focus goes. */}
      {from.why && (
        <p tabIndex={-1} ref={focusOnMount}>
          {from.why}
        </p>
      )}
      <Field autoFocus={!from.why} label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" error={refused('name')} />
      <Field label={t('symbol')} value={symbol} onChange={setSymbol} isRequired maxLength={40} autoComplete="off" error={refused('symbol')} inputProps={{ autoCapitalize: 'characters', spellCheck: false }} />
      <Field label={t('isin')} hint={t('optional')} value={isin} onChange={setIsin} maxLength={14} autoComplete="off" error={refused('isin')} />
      <label className="field">
        <span>{t('nature')}</span>
        <select value={nature} onChange={(event) => setNature(event.target.value as typeof nature)}>
          <option value="security">{t('nature_security')}</option>
          <option value="crypto">{t('nature_crypto')}</option>
        </select>
      </label>
      <label className="field">
        <span>{t('currency')}</span>
        <select value={currency} onChange={(event) => setCurrency(event.target.value)}>
          {currencies.map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
      </label>
      <ErrorMessage error={error} />
      <Button variant="primary" type="submit" isPending={busy}>
        {t('save')}
      </Button>
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </form>
  )
}
