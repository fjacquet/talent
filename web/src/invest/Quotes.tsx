// The automatic quotes of a position: their source, always named, and the listing that they follow.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { useAction } from '../ui/useAction'
import { decimalText } from './format'
import type { Holding } from './queries'

/** Said under every price that comes from there, with the day of the price. */
export function QuoteSource({ symbol, day }: { symbol?: string; day: string }) {
  const { t } = useTranslation()
  return (
    <p className="hint">
      <a href={`https://finance.yahoo.com/${symbol ? `quote/${encodeURIComponent(symbol)}` : ''}`} target="_blank" rel="noreferrer">
        {t('quotesSource')}
      </a>
      {` · ${t('quotesDay', { day: writtenDate(day) })}`}
    </p>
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
      {open && <QuoteDialog holding={h} onClose={() => setOpen(false)} />}
    </Card>
  )
}

function QuoteDialog({ holding: h, onClose }: { holding: Holding; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [typed, setTyped] = useState('')
  const [asked, setAsked] = useState('')
  const found = useQuery({
    queryKey: ['quoteSearch', space.id, h.id, asked],
    queryFn: async () =>
      (await api.POST('/spaces/{space}/holdings/{id}/quote-search', { params: { path: { space: space.id, id: h.id } }, body: { symbol: asked } })).data!,
    // Each search goes to the source: none is made again on its own.
    retry: false,
    staleTime: Infinity,
    refetchOnReconnect: false,
    gcTime: 0,
  })
  const choose = (quote_symbol: string) =>
    void run(async () => {
      await api.PATCH('/spaces/{space}/holdings/{id}', { params: { path: { space: space.id, id: h.id } }, body: { quote_symbol } })
      onClose()
      await refresh()
      // The server asks for the closes on its own, after it has answered.
      if (quote_symbol !== '-') for (const wait of [2000, 6000]) setTimeout(() => void refresh(), wait)
    })
  const price = (value: string, currency: string) => `${decimalText(value, i18n.language, 2)} ${currency}`
  return (
    <Dialog title={t('quoteChoose')} onClose={onClose}>
      <p className="hint">{t('quotesSource')}</p>
      {found.data?.trade_price && <p>{t('quoteTrade', { price: price(found.data.trade_price, h.currency), day: writtenDate(found.data.trade_day!) })}</p>}
      <div role="status">
        {found.isFetching && <p className="hint">{t('quoteSearching')}</p>}
        {found.data && !found.data.candidates.length && <p>{t('quoteNotFound')}</p>}
      </div>
      {!!found.data?.candidates.length && (
        <ul className="card list">
          {found.data.candidates.map((c) => (
            <li key={c.symbol}>
              <button type="button" className="position button plain" disabled={busy} onClick={() => choose(c.symbol)}>
                <span className="name">{c.name || c.symbol}</span>
                <span className="value">{c.price && price(c.price, c.currency)}</span>
                <span className="sub">
                  {[c.symbol, c.exchange, c.currency, c.day && writtenDate(c.day)].filter(Boolean).join(' · ')}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <ErrorMessage error={error ?? found.error} />
      <form
        onSubmit={(event) => {
          event.preventDefault()
          setAsked(typed.trim().toUpperCase())
        }}
      >
        <Field label={t('quoteTyped')} value={typed} onChange={setTyped} isRequired maxLength={31} autoComplete="off" inputProps={{ autoCapitalize: 'characters', spellCheck: false }} />
        <Button type="submit" isPending={found.isFetching}>
          {t('quoteSearch')}
        </Button>
      </form>
      {h.quote_symbol !== '-' && (
        <Button variant="link" onPress={() => choose('-')}>
          {t('quoteOff')}
        </Button>
      )}
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
