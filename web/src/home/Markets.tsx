// The market indices shipped with the program: their change at the last close and about a month of them.
// A level of an index is not an amount and is not shown.
import { useQuery, type QueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { QuoteSource } from '../invest/Quotes'
import { Change } from '../ui/Change'
import { Spark } from '../ui/Spark'

/** How often and how many times a card that is being asked for is read again. */
const again = { every: 5000, times: 12 }

type Read = components['schemas']['Markets'] & { reads: number }

/** What is kept after a reading, answer being absent when it failed; reads counts those of this pending spell. */
export function reading(last: Read | undefined, answer?: components['schemas']['Markets']): Read {
  const kept = answer ?? last ?? { pending: false, markets: [] }
  return { ...kept, reads: kept.pending ? (last?.pending ? last.reads : 0) + 1 : 0 }
}

const marketsQuery = (space: string) => ({
  queryKey: ['markets', space],
  // A card that cannot be read is absent, or stays as shown: it never says that the figures on screen may be old.
  queryFn: async ({ client, queryKey }: { client: QueryClient; queryKey: readonly unknown[] }) => {
    const last = () => client.getQueryData<Read>(queryKey)
    try {
      const { data } = await api.GET('/spaces/{space}/markets', { params: { path: { space } } })
      return reading(last(), data)
    } catch {
      return reading(last())
    }
  },
})

export function Markets() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { data } = useQuery({
    ...marketsQuery(space.id),
    refetchInterval: (query) => (query.state.data?.pending && query.state.data.reads <= again.times ? again.every : false),
  })
  if (!data?.markets.length) return null
  const latest = data.markets.map((m) => m.day).sort().at(-1)!
  return (
    <section className="home-markets" aria-labelledby="home-markets">
      <div className="section-head">
        <h2 id="home-markets">{t('marketsTitle')}</h2>
      </div>
      <div className="card">
        <p className="hint">{t('marketsClose')}</p>
        <ul className="list">
          {data.markets.map((m) => (
            <li key={m.symbol} className="index">
              <span>{m.name}</span>
              <Spark points={m.closes.map((c) => ({ day: c.day, value: c.price }))} />
              <Change ratio={Number(m.ratio)} />
            </li>
          ))}
        </ul>
        <QuoteSource day={latest} />
      </div>
    </section>
  )
}
