// Where one stands: the total of each currency, what it did in a month, and the year behind it.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { Balance } from '../accounts/Balance'
import { heldTotals } from '../accounts/total'
import { api } from '../api/client'
import type { accountsQuery } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText, shiftMonth } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { useOffline } from '../offline/Offline'
import { Button } from '../ui/Button'
import { Curve } from '../ui/Curve'
import { Money } from '../ui/Money'
import { drawn, knownDays, type Point } from '../ui/points'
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

export function Situation({ today, accounts }: { today: string; accounts: Accounts }) {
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
    ...heldTotals(accounts),
    ...(accounts.totals_out_of_range ?? []).map((currency) => ({ currency })),
  ]
  const failed = !offline && (situation.error ?? history.error)

  const rows = (
    <ul className="sit-rows">
      {totals.map(({ currency, amount }) => {
        const change = !offline && since! < today ? situation.data?.currencies.find((c) => c.currency === currency)?.change : undefined
        const line = offline ? undefined : history.data?.currencies.find((l) => l.currency === currency)
        return (
          <li key={currency}>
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
            {!offline && (wide ? <Year line={line} /> : <Spark line={line} />)}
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
            missing || '\u00a0'
          )}
        </p>
      )}
    </>
  )
}

const pointsOf = (line?: Line): Point[] => line?.points.map((p) => ({ day: p.date, value: p.balance?.amount })) ?? []

/** The year of one currency at a glance. It is read nowhere: the block leads to the report that is. */
function Spark({ line }: { line?: Line }) {
  const points = pointsOf(line)
  if (knownDays(points) < 2) return <span className="spark" />
  const { real, low, high } = drawn(points)
  const from = Date.parse(points[0].day)
  const span = Date.parse(points[points.length - 1].day) - from || 1
  const x = (day: string) => ((Date.parse(day) - from) / span) * 100
  const y = (value: number) => (high === low ? 15 : 2 + ((high - value) / (high - low)) * 26)
  return (
    <svg className="spark" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true">
      {real.map((run) => (
        <polyline key={run[0][0]} points={run.map(([day, value]) => `${x(day)},${y(value)}`).join(' ')} />
      ))}
    </svg>
  )
}

/** The same year on a computer, where any day of it is read, as in the reports. */
function Year({ line }: { line?: Line }) {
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
