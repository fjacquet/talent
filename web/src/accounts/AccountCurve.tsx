// The balance of one account at the end of each day, a line per currency: for who reads the account.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, shiftMonth, today } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { useOffline } from '../offline/Offline'
import { Segments } from '../reports/Segments'
import { Card } from '../ui/Card'
import { Curve } from '../ui/Curve'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import type { Period } from '../ui/points'

/** level is a line to reach, in the currency of the account. */
export function AccountCurve({ account, level }: { account: Account; level?: { value: string; label: string } }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const [period, setPeriod] = useState<Period>('year')
  // A year asks every day of it; all asks the finest step that fits, from the opening on.
  const query =
    period === 'month' ? ({ account: account.id, step: 'day' } as const)
    : period === 'year' ? ({ account: account.id, step: 'day', from: shiftMonth(today(), -12) } as const)
    : ({ account: account.id, step: 'auto' } as const)
  const report = useQuery({
    queryKey: ['net-worth', space.id, query],
    placeholderData: keepPreviousData,
    // The device's copy has no history: nothing is asked without the network.
    enabled: !offline,
    queryFn: async () =>
      (await api.GET('/spaces/{space}/reports/net-worth', { params: { path: { space: space.id }, query } })).data!,
  })
  if (offline) return null
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  return (
    <section aria-labelledby="account-curve" className="no-print">
      <h2 id="account-curve">{t('accountCurve')}</h2>
      <Segments
        label={t('accountCurvePeriod')}
        value={period}
        options={[
          ['month', t('curveMonth')],
          ['year', t('curveYear')],
          ['all', t('curveAll')],
        ]}
        onChange={setPeriod}
      />
      {!report.data ? (
        <Pending queries={[report]} />
      ) : (
        <>
          {report.data.currencies.map(({ currency, points }) => {
            const unpriced = points[points.length - 1].unpriced
            return (
              <Card key={currency} className="history-card">
                <h3>{t('accountCurveIn', { currency })}</h3>
                {points.every((p) => !p.balance) && <p className="now">{t('valueUnknown')}</p>}
                <Curve
                  key={period}
                  label={t('accountCurveLabel', { currency, from: day(points[0].date), to: day(points[points.length - 1].date) })}
                  points={points.map((p) => ({ day: p.date, value: p.balance?.amount }))}
                  say={(value) => <Money value={value} currency={currency} emphasis />}
                  text={(value) => formatMoney({ amount: value, currency }, i18n.language)}
                  level={currency === account.currency ? level : undefined}
                />
                {unpriced && <p className="hint">{t('unpriced', { what: unpriced.join(', ') })}</p>}
              </Card>
            )
          })}
          {report.data.out_of_range?.map((currency) => (
            <p key={currency} className="out-of-range">
              {t('outOfRange', { currency })}
            </p>
          ))}
          {!report.data.currencies.length && !report.data.out_of_range && <p className="hint">{t('noCurve')}</p>}
        </>
      )}
    </section>
  )
}
