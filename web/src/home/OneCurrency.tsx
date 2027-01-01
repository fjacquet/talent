// Where one stands, in one currency: the only place where currencies are added up, each at the rate of its day.
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { components } from '../api/schema'
import { dateText, shiftMonth } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Money } from '../ui/Money'
import { Spark } from '../ui/Spark'
import { useWide } from '../ui/useWide'
import { pointsOf, Year } from './Situation'

type Converted = components['schemas']['ConvertedSituation']

/** Without data yet, the places of its figures, and the note that says why. */
export function OneCurrency({ data, today, note }: { data?: Converted; today: string; note?: string }) {
  const { t, i18n } = useTranslation()
  const wide = useWide()
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'long' })
  const since = data && (data.since === shiftMonth(today, -1) ? t('sinceMonth') : t('curveSince', { day: day(data.since) }))
  const line = data && { currency: data.currency, points: data.points }
  const notes = data
    ? [
        data.rates_on && t('situationRates', { date: day(data.rates_on) }),
        data.without_rate?.length &&
          t('situationWithoutRate', { currencies: data.without_rate.map((m) => formatMoney(m, i18n.language)).join(', ') }),
        data.added_accounts && t('withoutAccounts', { count: data.added_accounts }),
        data.added_holdings && t('withoutHoldings', { count: data.added_holdings }),
        data.unpriced && t('withoutUnpriced', { count: data.unpriced }),
        data.left_out && t('situationCurveWithout', { count: data.left_out }),
      ].filter(Boolean)
    : [note]
  const body = (
    <ul className="sit-rows one">
      <li className="drawn">
        <p className="sit-figures">
          {data?.total ? (
            <Money value={data.total.amount} currency={data.total.currency} emphasis />
          ) : data ? (
            t('situationNoTotal')
          ) : (
            <span className="money big">{'\u00a0'}</span>
          )}
          {(!data || (data.change && data.since < today)) && (
            <span className="sit-change">
              {data?.change && (
                <>
                  <Money value={data.change.amount} currency={data.change.currency} signed neutral />
                  <span>{since}</span>
                </>
              )}
            </span>
          )}
        </p>
        {wide ? <Year line={line} /> : <Spark points={pointsOf(line)} />}
      </li>
    </ul>
  )
  return (
    <>
      <div className="sit-head">
        <h2 className="eyebrow" id="situation">
          {t('mySituation')}
        </h2>
        {wide && (
          <Link to="/reports/net-worth">
            {t('netWorth')}
            <ChevronRight aria-hidden="true" />
          </Link>
        )}
      </div>
      {wide ? (
        body
      ) : (
        <Link to="/reports/net-worth" className="figures-link">
          {body}
        </Link>
      )}
      <p className="sit-notes">{notes.join(' · ') || '\u00a0'}</p>
    </>
  )
}
