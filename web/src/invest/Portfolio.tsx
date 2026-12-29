// The positions of an account of securities, on its page.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Plus, Upload } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { AddHolding } from './AddHolding'
import { decimalText, firstOf, ownText } from './format'
import { portfolioQuery, type Position } from './queries'
import { QuoteQueue, QuoteSource, SplitWarning } from './Quotes'
import { readText } from '../imports/upload'

export function Portfolio({ account }: { account: Account }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery(portfolioQuery(space.id, account.id))
  const [dialog, setDialog] = useState<'holding' | 'prices'>()
  // Taken when the button is pressed: the list changes under a choice.
  const [queue, setQueue] = useState<Position[]>()
  const editable = canEdit(account)
  // The day of the latest quote that the list shows, when it shows one.
  const quoted = query.data?.flatMap((p) => (p.quoted ? [p.price_day!] : [])).sort().at(-1)
  // Held, asked for when a listing is chosen, and none chosen yet.
  const undecided = query.data?.filter((p) => p.quotes_on && !p.quote_symbol && /[1-9]/.test(p.quantity)) ?? []
  return (
    <section aria-labelledby="positions">
      <h2 id="positions">{t('positions')}</h2>
      {editable && (
        <div className="actions">
          {!!query.data?.length && (
            <Link to={`/accounts/${account.id}/trade`} className="button primary">
              <Plus aria-hidden="true" />
              {t('newTrade')}
            </Link>
          )}
          {undecided.length > 0 && <Button onPress={() => setQueue(undecided)}>{t('quoteChooseAll', { n: undecided.length })}</Button>}
          <Button onPress={() => setDialog('holding')}>
            <Plus aria-hidden="true" />
            {t('newHolding')}
          </Button>
          {!!query.data?.length && (
            <Button variant="link" onPress={() => setDialog('prices')}>
              <Upload aria-hidden="true" />
              {t('importPrices')}
            </Button>
          )}
        </div>
      )}
      {!query.data ? (
        <Pending queries={[query]} />
      ) : !query.data.length ? (
        <p className="card">{t('noPosition')}</p>
      ) : (
        <ul className="card list">
          {query.data.map((position) => (
            <li key={position.id}>
              <Row position={position} />
              <SplitWarning position={position} editable={editable} />
            </li>
          ))}
        </ul>
      )}
      {quoted && <QuoteSource day={quoted} />}
      {queue && <QuoteQueue positions={queue} onClose={() => setQueue(undefined)} />}
      {dialog === 'holding' && query.data && <AddHolding account={account} positions={query.data} onClose={() => setDialog(undefined)} />}
      {dialog === 'prices' && <ImportPrices onClose={() => setDialog(undefined)} />}
    </section>
  )
}

/** A position and what it is worth; account names its account where several are listed. */
export function Row({ position: p, account }: { position: Position; account?: string }) {
  const { t, i18n } = useTranslation()
  return (
    <Link to={`/holdings/${p.id}`} className="position">
      <span className="name">{p.name}</span>
      <span className="value">
        {p.value ? <Money value={p.value.amount} currency={p.value.currency} /> : <span className="out-of-range">{t('noPrice')}</span>}
      </span>
      <span className="sub">
        {[
          account,
          `${ownText(p.quantity, i18n.language)} ${p.symbol}`,
          p.price && `${decimalText(p.price, i18n.language, 2)} ${p.price_currency ?? p.currency}, ${writtenDate(p.price_day!)}`,
          p.old_price && t('oldPrice'),
        ]
          .filter(Boolean)
          .join(' · ')}
      </span>
      {p.unrealised && (
        <span className="gain">
          <span className="sr-only">{t('unrealised')} </span>
          <Money value={p.unrealised.amount} currency={p.unrealised.currency} signed />
        </span>
      )}
      <ChevronRight aria-hidden="true" className="chevron" />
    </Link>
  )
}

function ImportPrices({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [done, setDone] = useState<components['schemas']['PriceImport']>()
  async function read(file: File) {
    const { data } = await api.POST('/spaces/{space}/prices', { params: { path: { space: space.id } }, body: { data: await readText(file) } })
    setDone(data)
    await refresh()
  }
  return (
    <Dialog title={t('importPrices')} onClose={onClose}>
      <p className="hint">{t('importPricesHint')}</p>
      <label className="field">
        <span>{t('pricesFile')}</span>
        <input
          type="file"
          accept=".csv,text/csv"
          disabled={busy}
          onChange={(event) => {
            const file = event.target.files?.[0]
            if (file) void run(() => read(file))
          }}
        />
      </label>
      <div role="status">
        {done && (
          <Card>
            <p>{t('pricesTaken', { count: done.prices })}</p>
            {done.unmatched.length > 0 && (
              <p>
                {t('pricesUnmatched', { lines: firstOf(done.unmatched).shown.join(', ') })}
                {firstOf(done.unmatched).others > 0 && ` ${t('andMore', { count: firstOf(done.unmatched).others })}`}
              </p>
            )}
            {firstOf(done.rejected).shown.map((r) => (
              <p key={r.line} className="out-of-range">
                {t('priceRejected', { line: r.line, reason: t(`priceReason_${r.reason}`) })}
              </p>
            ))}
            {firstOf(done.rejected).others > 0 && <p className="out-of-range">{t('andMore', { count: firstOf(done.rejected).others })}</p>}
          </Card>
        )}
      </div>
      <ErrorMessage error={error} />
      <Button variant="link" onPress={onClose}>
        {t('close')}
      </Button>
    </Dialog>
  )
}
