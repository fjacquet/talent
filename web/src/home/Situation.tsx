// Where one stands: the total of each currency, what it did in a month, and the year behind it.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Balance } from '../accounts/Balance'
import { heldCurrencies } from '../accounts/total'
import { api } from '../api/client'
import type { accountsQuery } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, shiftMonth } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { useOffline } from '../offline/Offline'
import { Button } from '../ui/Button'
import { OneCurrency } from './OneCurrency'
import { Curve } from '../ui/Curve'
import { Money } from '../ui/Money'
import { Spark } from '../ui/Spark'
import type { Point } from '../ui/points'
import { useWide } from '../ui/useWide'

type Accounts = Awaited<ReturnType<ReturnType<typeof accountsQuery>['queryFn']>>
type Situation = components['schemas']['Situation']
type Line = components['schemas']['NetWorthReport']['currencies'][number]

/** What the changes leave out, and what the totals lack, on one line. */
function useMissing(situation: Situation | undefined, accounts: Accounts) {
  const { t } = useTranslation()
  if (!situation) return ''
  const sum = (key: 'added_accounts' | 'added_holdings' | 'unpriced') => situation.currencies.reduce((n, c) => n + c[key], 0)
  const counts = [
    ['withoutAccounts', sum('added_accounts')],
    ['withoutHoldings', sum('added_holdings')],
    ['withoutUnpriced', Math.max(sum('unpriced'), accounts.unpriced?.length ?? 0)],
    ['withoutBalanceOnly', situation.left_out],
  ] as const
  return counts.flatMap(([key, count]) => (count ? [t(key, { count })] : [])).join(' · ')
}

type Props = { today: string; accounts: Accounts }

/** Each currency by itself, or all of them in the one that the person chose, once there are rates for it. */
export function Situation(props: Props) {
  const { t } = useTranslation()
  const { space, me } = useSession()
  const offline = useOffline()
  const currency = me.situation_currency
  const converted = useQuery({
    queryKey: ['situation', space.id, props.today, currency],
    enabled: !offline && !!currency,
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/situation/converted', { params: { path: { space: space.id }, query: { currency: currency! } } })).data!,
    // The first question of a server that has just started waits for the rates.
    refetchInterval: (query) => query.state.status !== 'error' && !!query.state.data?.pending && 2000,
  })
  if (!currency || offline) return <ByCurrency {...props} />
  if (converted.data?.ready) return <OneCurrency data={converted.data} today={props.today} />
  // On its way, the block already has the shape it will keep.
  if (converted.isPending) return <OneCurrency today={props.today} note={t('loading')} />
  if (converted.data?.pending) return <OneCurrency today={props.today} note={t('situationRatesComing')} />
  return <ByCurrency {...props} note={t(converted.error ? 'situationFailed' : 'situationNoRates')} />
}

function ByCurrency({ today, accounts, note }: Props & { note?: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const wide = useWide()
  const path = { space: space.id }
  const situation = useQuery({
    queryKey: ['situation', space.id, today],
    enabled: !offline,
    queryFn: async () => (await api.GET('/spaces/{space}/reports/situation', { params: { path } })).data!,
  })
  const query = { step: 'auto', from: shiftMonth(today, -12) } as const
  const history = useQuery({
    queryKey: ['net-worth', space.id, query],
    enabled: !offline,
    queryFn: async () => (await api.GET('/spaces/{space}/reports/net-worth', { params: { path, query } })).data!,
  })
  const missing = useMissing(situation.data, accounts)
  const since = situation.data?.since
  const sinceText =
    since === shiftMonth(today, -1)
      ? t('sinceMonth')
      : since && t('curveSince', { day: dateText(since, i18n.language, { day: 'numeric', month: 'long' }) })
  const totals: { currency: string; amount?: string }[] = [
    ...accounts.totals,
    ...(accounts.totals_out_of_range ?? []).map((currency) => ({ currency })),
  ]
  const failed = !offline && (situation.error ?? history.error)
  // A currency in which nothing is held says its figure, without a curve under it.
  const held = heldCurrencies(accounts.accounts)
  const curves = totals.filter((total) => held.has(total.currency)).length

  const rows = (
    <ul className={curves === 1 ? 'sit-rows one' : 'sit-rows'}>
      {totals.map(({ currency, amount }) => {
        const change = !offline && since! < today ? situation.data?.currencies.find((c) => c.currency === currency)?.change : undefined
        const line = offline ? undefined : history.data?.currencies.find((l) => l.currency === currency)
        return (
          <li key={currency} className={held.has(currency) ? 'drawn' : undefined}>
            <p className="sit-figures">
              <Balance currency={currency} amount={amount} emphasis />
              {/* Its place is kept while it is on its way. */}
              {!offline && (
                <span className="sit-change">
                  {change && (
                    <>
                      <Money value={change.amount} currency={change.currency} signed neutral />
                      <span>{sinceText}</span>
                    </>
                  )}
                </span>
              )}
            </p>
            {!offline && held.has(currency) && (wide ? <Year line={line} /> : <Spark points={pointsOf(line)} />)}
          </li>
        )
      })}
    </ul>
  )

  return (
    <>
      <div className="sit-head">
        <h2 className="eyebrow" id="situation">
          {t('mySituation')}
        </h2>
        {wide && !offline && (
          <Link to="/reports/net-worth">
            {t('netWorth')}
            <ChevronRight aria-hidden="true" />
          </Link>
        )}
      </div>
      {wide || offline ? (
        rows
      ) : (
        <Link to="/reports/net-worth" className="figures-link">
          {rows}
        </Link>
      )}
      {!offline && (
        <p className="sit-notes">
          {failed ? (
            <>
              {t('situationFailed')}{' '}
              <Button
                onPress={() => {
                  void situation.refetch()
                  void history.refetch()
                }}
              >
                {t('retry')}
              </Button>
            </>
          ) : (
            [note, missing].filter(Boolean).join(' · ') || '\u00a0'
          )}
        </p>
      )}
    </>
  )
}

/* The year of one currency: on a phone the block leads to the report where it is read. */
export const pointsOf = (line?: Line): Point[] => line?.points.map((p) => ({ day: p.date, value: p.balance?.amount })) ?? []

/** The same year on a computer, where any day of it is read, as in the reports. */
export function Year({ line }: { line?: Line }) {
  const { t, i18n } = useTranslation()
  const points = pointsOf(line)
  if (!line || !points.some((p) => p.value !== undefined)) return <div className="year" />
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  return (
    <div className="year">
      <Curve
        quiet
        label={t('chartLabel', { currency: line.currency, from: day(points[0].day), to: day(points[points.length - 1].day) })}
        points={points}
        say={(value) => <Money value={value} currency={line.currency} />}
        text={(value) => formatMoney({ amount: value, currency: line.currency }, i18n.language)}
      />
    </div>
  )
}
