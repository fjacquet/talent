// The automatic quotes of a position: their source, always named, and the listing that they follow.
import { ExternalLink } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { decimalText } from './format'
import type { Holding, Position } from './queries'

const yahoo = (symbol = '') => `https://finance.yahoo.com/${symbol && `quote/${encodeURIComponent(symbol)}`}`

/** Said under every price that comes from there, with the day of the price. */
export function QuoteSource({ symbol, day }: { symbol?: string; day: string }) {
  const { t } = useTranslation()
  return (
    <p className="hint">
      <a href={yahoo(symbol)} target="_blank" rel="noreferrer">
        {t('quotesSource')}
      </a>
      {` · ${t('quotesDay', { day: writtenDate(day) })}`}
    </p>
  )
}

/** The page of the listing: nothing leaves until it is touched. */
export function SeeOnYahoo({ symbol }: { symbol: string }) {
  const { t } = useTranslation()
  return (
    <a href={yahoo(symbol)} target="_blank" rel="noreferrer" className="button plain">
      <ExternalLink aria-hidden="true" />
      {t('seeOnYahoo', { symbol })}
    </a>
  )
}

export function QuoteCard({ holding: h }: { holding: Holding }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const chosen = h.quote_symbol === '-' ? t('quoteNone') : (h.quote_symbol ?? t('quoteUndecided'))
  return (
    <Card>
      <p>
        {t('quotes')} : <strong>{chosen}</strong>
      </p>
      <Button onPress={() => setOpen(true)}>{t(h.quote_symbol ? 'quoteChange' : 'quoteChoose')}</Button>
      {open && <QuoteDialog holding={h} onClose={() => setOpen(false)} onDone={() => setOpen(false)} />}
    </Card>
  )
}

/** A split that the source announces and no movement says: entered in one step, or dismissed for good. */
export function SplitWarning({ position: p, editable }: { position: Position; editable: boolean }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const split = p.announced_split
  if (!split) return null
  const number = (value: string) => decimalText(value, i18n.language)
  // Entered already, on a day that cannot stand for that of the source: that movement is to be corrected.
  const entered = split.trade_id
  const form = new URLSearchParams(
    entered ? { holding: p.id, day: split.day } : { holding: p.id, kind: 'split', day: split.day, quantity: split.numerator, per: split.denominator },
  )
  const written = (day: string) => dateText(day, i18n.language, { day: 'numeric', month: 'long' })
  return (
    <div className="split-warning">
      <p className="out-of-range">
        {t(entered ? 'splitOtherDay' : 'splitAnnounced', {
          new: number(split.numerator),
          old: number(split.denominator),
          day: written(split.day),
          entered: split.entered_day && written(split.entered_day),
        })}
      </p>
      {editable && (
        <div className="actions">
          <Link to={`/accounts/${p.account_id}/trade${entered ? `/${entered}` : ''}?${form}`} className="button">
            {t(entered ? 'splitCorrect' : 'splitEnter')}
          </Link>
          <Button
            variant="link"
            isPending={busy}
            onPress={() =>
              void run(async () => {
                await api.PATCH('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id: p.id } }, body: { dismiss_split: split.day } })
                await refresh()
              })
            }
          >
            {t('splitNot')}
          </Button>
        </div>
      )}
      <ErrorMessage error={error} />
    </div>
  )
}

export type Candidate = components['schemas']['QuoteSuggestions']['candidates'][number]

/** The listings found. With `chosen`, one is marked and nothing happens yet; else a tap takes it. */
export function Listings({ candidates, chosen, disabled, onChoose }: { candidates: Candidate[]; chosen?: string; disabled: boolean; onChoose: (c: Candidate) => void }) {
  const { t, i18n } = useTranslation()
  const list = (
    <ul className="card list">
      {candidates.map((c) => {
        const text = (
          <>
            <span className="name">{c.name || c.symbol}</span>
            <span className="value">{c.price && `${decimalText(c.price, i18n.language, 2)} ${c.currency}`}</span>
            <span className="sub">{[c.symbol, c.nature && t(`nature_${c.nature}`), c.exchange, c.currency, c.day && writtenDate(c.day)].filter(Boolean).join(' · ')}</span>
          </>
        )
        return (
          <li key={c.symbol}>
            {chosen === undefined ? (
              <button type="button" className="position" disabled={disabled} onClick={() => onChoose(c)}>
                {text}
              </button>
            ) : (
              <label className="position pick">
                <input type="radio" name="listing" checked={chosen === c.symbol} disabled={disabled} onChange={() => onChoose(c)} />
                {text}
              </label>
            )}
          </li>
        )
      })}
    </ul>
  )
  return chosen === undefined ? (
    list
  ) : (
    <div role="radiogroup" aria-label={t('addListings')}>
      {list}
    </div>
  )
}

/** Reads again at once, then twice more: the server asks for the closes on its own, after it has answered. */
export async function refreshWithCloses(refresh: () => Promise<unknown>) {
  await refresh()
  for (const wait of [2000, 6000]) setTimeout(() => void refresh(), wait)
}

type Listed = Pick<Position, 'id' | 'name' | 'currency' | 'quote_symbol'>

/** « Choisir les cours » for those held, asked for when a listing is chosen and without one. With `said`, why. */
export function ChooseListings({ positions, said }: { positions: Position[]; said?: boolean }) {
  const { t } = useTranslation()
  // Taken when the button is pressed: the list changes under a choice.
  const [queue, setQueue] = useState<Position[]>()
  const undecided = positions.filter((p) => p.quotes_on && !p.quote_symbol && /[1-9]/.test(p.quantity))
  const button = undecided.length > 0 && <Button onPress={() => setQueue(undecided)}>{t('quoteChooseAll', { n: undecided.length })}</Button>
  return (
    <>
      {said && button ? (
        <Card>
          <p>{t('marketUndecided', { count: undecided.length })}</p>
          {button}
        </Card>
      ) : (
        button
      )}
      {queue && <QuoteQueue positions={queue} onClose={() => setQueue(undefined)} />}
    </>
  )
}

/** The choice for each of several positions in turn: one tap each, skipped or stopped at will. */
function QuoteQueue({ positions, onClose }: { positions: Listed[]; onClose: () => void }) {
  const [at, setAt] = useState(0)
  const next = () => (at + 1 < positions.length ? setAt(at + 1) : onClose())
  return <QuoteDialog key={positions[at].id} holding={positions[at]} onClose={onClose} onDone={next} onSkip={next} />
}

function QuoteDialog({ holding: h, onClose, onDone, onSkip }: { holding: Listed; onClose: () => void; onDone: () => void; onSkip?: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const search = useAction()
  const [typed, setTyped] = useState('')
  const [found, setFound] = useState<components['schemas']['QuoteSuggestions']>()
  // Each search goes to the source: asked when the person asks, never by a reading made again. A search
  // that is left is cancelled, so that the server stops asking.
  const running = useRef<AbortController>(undefined)
  const look = (symbol: string) => {
    running.current?.abort()
    const { signal } = (running.current = new AbortController())
    void search.run(async () => {
      setFound(undefined)
      try {
        setFound((await api.POST('/spaces/{space}/holdings/{id}/quote-search', { params: { path: { space: space.id, id: h.id } }, body: { symbol }, signal })).data)
      } catch (failure) {
        if (!signal.aborted) throw failure
      }
    })
  }
  useEffect(() => {
    look('')
    return () => running.current?.abort()
    // Once, when the dialog opens.
  }, [])
  const choose = (quote_symbol: string) =>
    void run(async () => {
      await api.PATCH('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id: h.id } }, body: { quote_symbol } })
      onDone()
      await (quote_symbol === '-' ? refresh() : refreshWithCloses(refresh))
    })
  const price = (value: string, currency: string) => `${decimalText(value, i18n.language, 2)} ${currency}`
  return (
    <Dialog title={`${t('quoteChoose')} · ${h.name}`} onClose={onClose}>
      {/* The focus starts here: in the field, the keyboard of a phone would cover what was found. */}
      <p className="hint" tabIndex={-1} ref={(element) => element?.setAttribute('autofocus', '')}>
        {t('quotesSource')}
      </p>
      {found?.trade_price && <p>{t('quoteTrade', { price: price(found.trade_price, h.currency), day: writtenDate(found.trade_day!) })}</p>}
      <div role="status">
        {search.busy && <p className="hint">{t('quoteSearching')}</p>}
        {found && !found.candidates.length && <p>{t('quoteNotFound')}</p>}
      </div>
      {!!found?.candidates.length && <Listings candidates={found.candidates} disabled={busy} onChoose={(c) => void choose(c.symbol)} />}
      <ErrorMessage error={error ?? search.error} />
      <form
        onSubmit={(event) => {
          event.preventDefault()
          look(typed.trim().toUpperCase())
        }}
      >
        <Field label={t('quoteTyped')} value={typed} onChange={setTyped} isRequired maxLength={31} autoComplete="off" inputProps={{ autoCapitalize: 'characters', spellCheck: false }} />
        <Button type="submit" isPending={search.busy}>
          {t('quoteSearch')}
        </Button>
      </form>
      {h.quote_symbol !== '-' && (
        <Button variant="link" onPress={() => choose('-')}>
          {t('quoteOff')}
        </Button>
      )}
      {onSkip && (
        <Button variant="link" onPress={onSkip}>
          {t('quoteSkip')}
        </Button>
      )}
      <Button variant="link" onPress={onClose}>
        {t(onSkip ? 'quoteStop' : 'cancel')}
      </Button>
    </Dialog>
  )
}
