// Under a curve: what happened on the day chosen, or over the days that its point covers.
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Operation } from '../api/client'
import { useBooks, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, today } from '../lib/dateInput'
import { OperationDays, OperationRow } from '../operations/OperationRow'
import { ErrorMessage } from './ErrorMessage'

/** The words for the days from to to, both included: one of three texts, for one day or for several. */
export function useDays(from: string, to: string) {
  const { t, i18n } = useTranslation()
  const year = from.slice(0, 4) === today().slice(0, 4) && to.startsWith(from.slice(0, 4)) ? undefined : ('numeric' as const)
  const full = { day: 'numeric', month: 'long', year } as const
  // French says the month once: du 3 au 9 mars.
  const once = i18n.language === 'fr' && from.slice(0, 7) === to.slice(0, 7)
  const span = { from: dateText(from, i18n.language, once ? { day: 'numeric' } : full), to: dateText(to, i18n.language, full) }
  return (one: string, several: string) => t(from === to ? one : several, span)
}

/** The accounts of a currency as a filter of the operations: named one by one only when some do not count. */
export function ofCurrency(accounts: Account[], currency: string, counts: (a: Account) => boolean): Record<string, string> {
  const all = accounts.filter((a) => a.currency === currency)
  const counted = all.filter(counts)
  return counted.length < all.length ? { currency, among: counted.map((a) => a.id).join() } : { currency }
}

export function Block({ title, children }: { title?: string; children?: ReactNode }) {
  return (
    <div className="that-day">
      {title && <p className="hint">{title}</p>}
      {children}
    </div>
  )
}

/** How long a choice stays before its operations are asked for. */
const settling = 250

/**
 * Three operations of the days and the way to all of them. The filter is that of the list of operations;
 * one with state planned says what is to come, and nothing when none is written: habits and the days of a
 * series further ahead are part of the line too.
 */
export function ThatDay({ from, to, filter }: { from: string; to: string; filter: Record<string, string> }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books } = useBooks(space.id)
  const words = useDays(from, to)
  const [asked, setAsked] = useState<{ from: string; to: string }>()
  useEffect(() => {
    const timer = setTimeout(() => setAsked({ from, to }), settling)
    return () => clearTimeout(timer)
  }, [from, to])
  // An empty value of the filter removes: from, to reach back to what is late.
  const selection = (days: { from: string; to: string }) =>
    Object.fromEntries(Object.entries({ state: 'posted', ...days, ...filter }).filter(([, v]) => v))
  const found = useQuery({
    queryKey: ['operations', space.id, 'day', asked && selection(asked)],
    enabled: !!asked,
    queryFn: async () => {
      const { among, state, ...rest } = selection(asked!)
      const query = { ...rest, state: state as Operation['state'], ...(among && { among: among.split(',') }), limit: 3 }
      return (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
    },
  })
  const planned = filter.state === 'planned'
  // Nothing of the days before is left under the words of these.
  const page = asked?.from === from && asked.to === to ? found.data : undefined
  const title = planned ? words('plannedDay', 'plannedSpan') : words('thatDay', 'thatSpan')
  if (!page || !books) {
    return (
      <Block title={planned ? undefined : title}>
        <ErrorMessage error={found.error} />
      </Block>
    )
  }
  if (!page.count) {
    if (!planned) return <Block title={words('nothingThatDay', 'nothingSpan')} />
    return from === to ? null : <Block title={words('thatDay', 'thatRange')} />
  }
  const rows = { space: space.id, ...books }
  return (
    <Block title={title}>
      {from === to ? (
        <ul className="ops">
          {page.operations.map((o) => (
            <OperationRow key={o.id} operation={o} {...rows} />
          ))}
        </ul>
      ) : (
        <OperationDays operations={page.operations} today={today()} level="h3" {...rows} />
      )}
      <Link className="button plain" to={`/operations?${new URLSearchParams(selection({ from, to }))}`}>
        {t('seeNOperations', { count: page.count })}
      </Link>
    </Block>
  )
}
