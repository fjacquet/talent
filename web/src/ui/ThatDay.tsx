// Under a curve: what happened on the day chosen, or over the days that its point covers.
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type Ref } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, type Operation } from '../api/client'
import { useBooks, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { short } from '../i18n'
import { dateText, today } from '../lib/dateInput'
import { dayOf, OperationDays, OperationRow } from '../operations/OperationRow'
import { ErrorMessage } from './ErrorMessage'

/** The words for the days from from to to, both included, or for all up to to when from is empty. */
export function useDays(from: string, to: string) {
  const { t, i18n } = useTranslation()
  const year = (from || to).slice(0, 4) === today().slice(0, 4) && to.startsWith((from || to).slice(0, 4)) ? undefined : ('numeric' as const)
  const full = { day: 'numeric', month: 'long', year } as const
  // French and Italian say the month once: du 3 au 9 mars.
  const once = ['fr', 'it'].includes(short(i18n.language)) && from.slice(0, 7) === to.slice(0, 7)
  const span = { from: from && dateText(from, i18n.language, once ? { day: 'numeric' } : full), to: dateText(to, i18n.language, full) }
  return (one: string, several: string) => t(!from ? `${several}UpTo` : from === to ? one : several, span)
}

/**
 * The accounts of a currency as a filter of the operations: named one by one only when some do not count,
 * and no filter at all when none does, for there is nothing to list.
 */
export function ofCurrency(accounts: Account[], currency: string, counts: (a: Account) => boolean) {
  const all = accounts.filter((a) => a.currency === currency)
  const counted = all.filter(counts)
  if (!counted.length) return undefined
  const filter: Record<string, string> = { currency }
  if (counted.length < all.length) filter.among = counted.map((a) => a.id).join()
  return filter
}

export function Block({ title, children, ref, height }: { title?: string; children?: ReactNode; ref?: Ref<HTMLDivElement>; height?: number }) {
  return (
    <div className="that-day" ref={ref} style={{ minHeight: height }}>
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
export function ThatDay({ from, to, until = to, filter, level = 'h4' }: {
  from: string
  to: string
  /** How far the list reaches, when the figure of the day counts what is dated later. */
  until?: string
  filter: Record<string, string>
  /** Of the days listed: one under the heading of the curve. */
  level?: 'h3' | 'h4'
}) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books } = useBooks(space.id)
  const words = useDays(from, to)
  // An empty value of the filter removes: from, to reach back to what is late.
  const selection = (days: { from: string; until: string }) =>
    Object.fromEntries(Object.entries({ state: 'posted', from: days.from, to: days.until, ...filter }).filter(([, v]) => v))
  const keyOf = (days: { from: string; until: string }) => ['operations', space.id, 'day', selection(days)]
  const client = useQueryClient()
  // Days already answered are in the first paint, so that a page come back to is as tall as it was left.
  const [asked, setAsked] = useState<{ from: string; to: string; until: string } | undefined>(() =>
    client.getQueryData(keyOf({ from, until })) ? { from, to, until } : undefined,
  )
  useEffect(() => {
    const timer = setTimeout(() => setAsked({ from, to, until }), settling)
    return () => clearTimeout(timer)
  }, [from, to, until])
  const found = useQuery({
    queryKey: asked ? keyOf(asked) : ['operations', space.id, 'day'],
    enabled: !!asked,
    queryFn: async () => {
      const { among, state, ...rest } = selection(asked!)
      const query = { ...rest, state: state as Operation['state'], ...(among && { among: among.split(',') }), limit: 3 }
      return (await api.GET('/spaces/{space}/operations', { params: { path: { space: space.id }, query } })).data!
    },
  })
  const planned = filter.state === 'planned'
  // Nothing of the days before is left under the words of these.
  const page = asked?.from === from && asked.to === to && asked.until === until ? found.data : undefined
  // While the next answer is awaited the block stays as tall as it was: a page that shrinks under a
  // finger would move the curve.
  const block = useRef<HTMLDivElement>(null)
  const height = useRef(0)
  const waiting = !page || !books
  useLayoutEffect(() => {
    if (!waiting) height.current = block.current?.getBoundingClientRect().height ?? 0
  })
  const title = planned ? words('plannedDay', 'plannedSpan') : words('thatDay', 'thatSpan')
  if (!page || !books) {
    return (
      <Block ref={block} height={height.current} title={planned ? undefined : title}>
        <ErrorMessage error={found.error} />
      </Block>
    )
  }
  if (!page.count) {
    if (!planned) return <Block ref={block} title={words('nothingThatDay', 'nothingSpan')} />
    return from === to ? null : <Block ref={block} title={words('thatDay', 'thatRange')} />
  }
  const rows = { space: space.id, ...books }
  // What reaches back to what is late, or on to tomorrow, says the day of each.
  return (
    <Block ref={block} title={title}>
      {from === to && filter.from !== '' && !page.operations.some((o) => dayOf(o) > to) ? (
        <ul className="ops">
          {page.operations.map((o) => (
            <OperationRow key={o.id} operation={o} {...rows} />
          ))}
        </ul>
      ) : (
        <OperationDays operations={page.operations} today={today()} level={level} {...rows} />
      )}
      <Link className="button plain" to={`/operations?${new URLSearchParams(selection({ from, until }))}`}>
        {t('seeNOperations', { count: page.count })}
      </Link>
    </Block>
  )
}
