// What the securities of one currency were worth, day by day.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useSession } from '../auth/session'
import { dateText, today } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { useOffline } from '../offline/Offline'
import { yearBefore } from '../reports/NetWorth'
import { Segments } from '../reports/Segments'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { knownDays, type Period } from '../ui/points'
import { moneyTick } from '../ui/scale'
import { securitiesQuery } from './queries'

/** children comes above the curve, and is told whether it is drawn: it then says the value. */
export function MarketCurve({ currency, children }: { currency: string; children: (drawn: boolean) => ReactNode }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const [period, setPeriod] = useState<Period>('year')
  const query =
    period === 'month' ? { step: 'day' as const }
    : period === 'year' ? yearBefore(today())
    : { step: 'auto' as const }
  const report = useQuery({ ...securitiesQuery(space.id, query), enabled: !offline, placeholderData: keepPreviousData })
  if (offline) return children(false)
  if (!report.data)
    return (
      <>
        {children(false)}
        <Pending queries={[report]} />
      </>
    )
  const line = report.data.currencies.find((l) => l.currency === currency)
  const points = line?.points.map((p) => ({ day: p.date, value: p.balance?.amount }))
  // A year of less than two days is no curve; a shorter period keeps the card, to get back from it.
  if (!line || !points?.some((p) => p.value !== undefined) || (period === 'year' && knownDays(points) < 2)) return children(false)
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  return (
    <>
      {children(true)}
      <Card className="history-card">
        <Segments
          label={t('marketCurvePeriod', { currency })}
          value={period}
          options={[
            ['month', t('curveMonth')],
            ['year', t('curveYear')],
            ['all', t('curveAll')],
          ]}
          onChange={setPeriod}
        />
        <Curve
          key={period}
          stale={report.isPlaceholderData}
          label={t('marketCurveLabel', { currency, from: day(points[0].day), to: day(points[points.length - 1].day) })}
          points={points}
          say={(value) => <Money value={value} currency={currency} emphasis />}
          text={(value) => formatMoney({ amount: value, currency }, i18n.language)}
          tick={moneyTick(i18n.language)}
        >
          {(_, to) => {
            // A day's figure leaves out the holdings without a price then: they are named.
            const names = line.points.find((p) => p.date === to)?.unpriced
            return names && <p className="hint">{t('unpriced', { what: names.join(', ') })}</p>
          }}
        </Curve>
        <p className="hint">{t('marketCurveNote')}</p>
      </Card>
    </>
  )
}
