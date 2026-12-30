// What the securities of one currency were worth, day by day.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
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
import type { Period } from '../ui/points'
import { moneyTick } from '../ui/scale'
import { securitiesQuery } from './queries'

export function MarketCurve({ currency }: { currency: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const [period, setPeriod] = useState<Period>('year')
  const query =
    period === 'month' ? { step: 'day' as const }
    : period === 'year' ? yearBefore(today())
    : { step: 'auto' as const }
  const report = useQuery({ ...securitiesQuery(space.id, query), enabled: !offline, placeholderData: keepPreviousData })
  if (offline) return null
  if (!report.data) return <Pending queries={[report]} />
  const points = report.data.currencies.find((l) => l.currency === currency)?.points.map((p) => ({ day: p.date, value: p.balance?.amount }))
  if (!points?.some((p) => p.value !== undefined)) return null
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  return (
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
      />
      <p className="hint">{t('marketCurveNote')}</p>
    </Card>
  )
}
