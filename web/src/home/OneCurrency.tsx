// Where one stands, in one currency: the only place where currencies are added up, each at the rate of its day.
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import type { components } from '../api/schema'
import { dateText, shiftMonth } from '../lib/dateInput'
import { Money } from '../ui/Money'
import { Spark } from '../ui/Spark'
import { useWide } from '../ui/useWide'
import { pointsOf, Year } from './Situation'

type Converted = components['schemas']['ConvertedSituation']

export function OneCurrency({ data, today }: { data: Converted; today: string }) {
  const { t, i18n } = useTranslation()
  const wide = useWide()
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'long' })
  const since = data.since === shiftMonth(today, -1) ? t('sinceMonth') : data.since && t('curveSince', { day: day(data.since) })
  const line = { currency: data.currency, points: data.points }
  const notes = [
    data.rates_on && t('situationRates', { date: day(data.rates_on) }),
    data.without_rate?.length && t('situationWithoutRate', { currencies: data.without_rate.join(', ') }),
    data.unpriced?.length && t('withoutUnpriced', { count: data.unpriced.length }),
    data.left_out && t('withoutBalanceOnly', { count: data.left_out }),
  ].filter(Boolean)
  const body = (
    <ul className="sit-rows one">
      <li className="drawn">
        <p className="sit-figures">
          {data.total ? <Money value={data.total.amount} currency={data.total.currency} emphasis /> : t('situationNoTotal')}
          {data.change && data.since! < today && (
            <span className="sit-change">
              <Money value={data.change.amount} currency={data.change.currency} signed neutral />
              <span>{since}</span>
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
