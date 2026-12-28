// One position: its figures, its movements and its prices.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { api, ApiError } from '../api/client'
import { accountsQuery, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { today } from '../lib/dateInput'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { decimalText, parseDecimal, readAs } from './format'
import { PriceCurve } from './PriceCurve'
import { QuoteCard, QuoteSource, SplitWarning } from './Quotes'
import { holdingQuery, type Holding } from './queries'

export function HoldingPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id = '' } = useParams()
  const holding = useQuery(holdingQuery(space.id, id))
  const accounts = useQuery(accountsQuery(space.id))
  if (holding.error instanceof ApiError && holding.error.code === 'not_found') return <Navigate to="/accounts" replace />
  if (!holding.data || !accounts.data) {
    return (
      <Page title={t('positions')}>
        <Pending queries={[holding, accounts]} />
      </Page>
    )
  }
  const account = accounts.data.accounts.find((a) => a.id === holding.data.account_id)
  return <Details key={id} holding={holding.data} editable={canEdit(account)} account={account?.name ?? ''} />
}

function Details({ holding: h, editable, account }: { holding: Holding; editable: boolean; account: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { error, run } = useAction()
  const [renaming, setRenaming] = useState(false)
  const price = (value: string, currency = h.currency) => `${decimalText(value, i18n.language, 2)} ${currency}`
  const money = (m?: { amount: string; currency: string }, signed?: boolean) =>
    m ? <Money value={m.amount} currency={m.currency} signed={signed} /> : '—'
  const some = (m?: { amount: string }) => !!m && /[1-9]/.test(m.amount)
  const facts: [string, React.ReactNode][] = [
    ['quantity', decimalText(h.quantity, i18n.language)],
    ['averageCost', h.average_cost ? price(h.average_cost) : '—'],
    ['cost', money(h.cost)],
    ['lastPrice', h.price ? [price(h.price, h.price_currency), writtenDate(h.price_day!), h.old_price && t('oldPrice')].filter(Boolean).join(' · ') : t('noPrice')],
    ['unrealised', money(h.unrealised, true)],
    ['realised', money(h.realised, true)],
    ['dividends', money(h.dividends)],
    ...(some(h.withheld_tax) ? [['withheld', money(h.withheld_tax)] as [string, React.ReactNode]] : []),
    ...(some(h.rewards) ? [['rewards', money(h.rewards)] as [string, React.ReactNode]] : []),
  ]
  return (
    <Page
      title={h.name}
      eyebrow={[h.symbol, h.isin, account].filter(Boolean).join(' · ')}
      head={<p className="hero-figure">{h.value ? <Money value={h.value.amount} currency={h.value.currency} emphasis /> : t('noPrice')}</p>}
    >
      <Link to={`/accounts/${h.account_id}`} className="back">
        <ChevronLeft aria-hidden="true" />
        {account}
      </Link>
      {editable && (
        <div className="actions">
          <Link to={`/accounts/${h.account_id}/trade?holding=${h.id}`} className="button primary">
            <Plus aria-hidden="true" />
            {t('newTrade')}
          </Link>
          <Button onPress={() => setRenaming(true)}>{t('edit')}</Button>
          {!h.trades.length && (
            <Button
              variant="link"
              className="danger"
              onPress={() =>
                void run(async () => {
                  await api.DELETE('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id: h.id } } })
                  navigate(`/accounts/${h.account_id}`)
                  await refresh()
                })
              }
            >
              {t('delete')}
            </Button>
          )}
        </div>
      )}
      <ErrorMessage error={error} />
      <SplitWarning position={h} editable={editable} />
      <Card>
        <dl className="facts">
          {facts.map(([name, value]) => (
            <div key={name}>
              <dt>{t(name)}</dt>
              <dd>{value}</dd>
            </div>
          ))}
        </dl>
        {h.unpriced_reward && <p className="hint">{t('unpricedReward')}</p>}
        {h.price_currency && h.cost && <p className="hint">{t('twoCurrencies', { cost: h.cost.currency, price: h.price_currency })}</p>}
        {h.quoted && <QuoteSource symbol={h.quote_symbol!} day={h.price_day!} />}
      </Card>
      <PriceCurve holding={h} />
      {h.quotes_on && editable && <QuoteCard holding={h} />}
      <h2>{t('trades')}</h2>
      {h.trades.length === 0 ? (
        <p className="card">{t('noTrade')}</p>
      ) : (
        <ul className="card list">
          {h.trades.map((trade) => {
            const sign = ['sell', 'out', 'fee'].includes(trade.kind) ? '−' : '+'
            const quantity =
              trade.kind === 'split'
                ? `${decimalText(trade.quantity, i18n.language)} : ${decimalText(trade.per ?? '1', i18n.language)}`
                : trade.kind !== 'dividend' && `${sign}${decimalText(trade.quantity, i18n.language)} ${h.symbol}`
            const row = (
              <>
                <span className="name">{t(`trade_${trade.swap_id ? 'swap' : trade.kind}`)}</span>
                <span className="value">{['buy', 'sell', 'dividend', 'in'].includes(trade.kind) && money(trade.amount)}</span>
                <span className="sub">
                  {[
                    writtenDate(trade.day),
                    quantity,
                    some(trade.fee) && `${t(trade.kind === 'dividend' ? 'withheld' : 'fees')} ${decimalText(trade.fee.amount, i18n.language, 2)}`,
                    trade.cancelled && t('cancelled'),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </span>
                {editable && <ChevronRight aria-hidden="true" className="chevron" />}
              </>
            )
            return (
              <li key={trade.id} className={trade.cancelled ? 'cancelled' : undefined}>
                {editable ? (
                  <Link to={`/accounts/${h.account_id}/trade/${trade.id}?holding=${h.id}`} className="position">
                    {row}
                  </Link>
                ) : (
                  <span className="position">{row}</span>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <h2>{t('prices')}</h2>
      {editable && <NewPrice holding={h} />}
      {h.prices.length > 0 && (
        <ul className="card list lines" aria-label={t('prices')}>
          {h.prices.map((p) => (
            <li key={p.day}>
              <span>
                {writtenDate(p.day)}
                <small className="hint">{t(`source_${p.source}`)}</small>
              </span>
              <span>{price(p.price)}</span>
              {editable && (
                <button
                  type="button"
                  className="button plain"
                  aria-label={t('deletePrice', { day: writtenDate(p.day) })}
                  onClick={() =>
                    void run(async () => {
                      await api.DELETE('/spaces/{space}/holdings/{id}/prices', { params: { path: { space: space.id, id: h.id } }, body: { day: p.day } })
                      await refresh()
                    })
                  }
                >
                  <Trash2 aria-hidden="true" />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {renaming && <Rename holding={h} onClose={() => setRenaming(false)} />}
    </Page>
  )
}

function NewPrice({ holding: h }: { holding: Holding }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [day, setDay] = useState(today)
  const [text, setText] = useState('')
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        const price = parseDecimal(text, 12)
        if (!price) return
        void run(async () => {
          await api.PUT('/spaces/{space}/holdings/{id}/prices', { params: { path: { space: space.id, id: h.id } }, body: { day, price } })
          setText('')
          await refresh()
        })
      }}
    >
      <Card>
        <Field
          label={t('priceIn', { currency: h.currency })}
          value={text}
          hint={readAs(text) && t('readAs', { value: decimalText(readAs(text)!, i18n.language) })}
          onChange={setText}
          isRequired
          validate={(value) => (parseDecimal(value, 12) ? true : t('decimalUnreadable'))}
          inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
        />
        <Field label={t('date')} value={day} onChange={setDay} isRequired inputProps={{ type: 'date' }} />
        <ErrorMessage error={error} />
        <Button type="submit" isPending={busy}>
          {t('savePrice')}
        </Button>
      </Card>
    </form>
  )
}

function Rename({ holding: h, onClose }: { holding: Holding; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [name, setName] = useState(h.name)
  const [symbol, setSymbol] = useState(h.symbol)
  const [isin, setIsin] = useState(h.isin ?? '')
  return (
    <Dialog title={t('edit')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            await api.PATCH('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id: h.id } }, body: { name, symbol, isin } })
            onClose()
            await refresh()
          })
        }}
      >
        <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" />
        <Field label={t('symbol')} value={symbol} onChange={setSymbol} isRequired maxLength={40} autoComplete="off" />
        <Field label={t('isin')} hint={t('optional')} value={isin} onChange={setIsin} maxLength={14} autoComplete="off" />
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
