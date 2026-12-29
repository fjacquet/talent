// What is left to spend until the next income: the card of the home page, and the calculation behind
// it. The server computes; this only words it.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { D } from '../money/money'
import { Page } from '../shell/Page'
import { BackLink, useHere } from '../ui/BackLink'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'

type Figure = components['schemas']['Leeway']
type Item = components['schemas']['LeewayItem']
type Amount = components['schemas']['Money']

const money = (m: Amount, signed?: boolean) => <Money value={m.amount} currency={m.currency} signed={signed} neutral />

function useLeeway() {
  const { space } = useSession()
  return useQuery({
    queryKey: ['leeway', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/reports/leeway', { params: { path: { space: space.id } } })).data!,
  })
}

function useDay() {
  const { i18n } = useTranslation()
  return (d: string) => dateText(d, i18n.language, { day: 'numeric', month: 'long' })
}

/** « Reste à vivre jusqu'au 25 janvier », or to the end of the month when no income is planned. */
function Title({ figure }: { figure: Figure }) {
  const { t } = useTranslation()
  const day = useDay()
  return <>{t(figure.income ? 'leewayUntil' : 'leewayMonth', { date: day(figure.until) })}</>
}

/** The figure: with an amount a day, or what is missing. */
function Left({ figure }: { figure: Figure }) {
  const { t } = useTranslation()
  const day = useDay()
  const short = new D(figure.left.amount).isNegative()
  if (short)
    return (
      <p className="out-of-range">
        {t('leewayShort')} <Money value={new D(figure.left.amount).abs().toString()} currency={figure.currency} emphasis />{' '}
        {t('leewayBefore', { date: day(figure.until) })}
      </p>
    )
  return (
    <>
      <p>
        <Money value={figure.left.amount} currency={figure.currency} emphasis />
      </p>
      {figure.per_day && (
        <p>
          {money(figure.per_day)} {t('leewayPerDay')}
        </p>
      )}
    </>
  )
}

/** What the figure does not know, the most serious first. */
function Warnings({ figure, first }: { figure: Figure; first?: boolean }) {
  const { t } = useTranslation()
  const lines = [
    ...figure.late_income.map((l) => (
      <>
        {t('leewayLate', { name: l.name })} {money(l.amount)}
      </>
    )),
    ...(figure.stopped ? [<>{t('leewayStopped', { count: figure.stopped })}</>] : []),
    ...(figure.unscheduled
      ? [
          <>
            {t('leewayUnscheduled', { count: figure.unscheduled.count })} {money(figure.unscheduled.about)}
          </>,
        ]
      : []),
  ]
  return (first ? lines.slice(0, 1) : lines).map((line, i) => (
    <p key={i} className="hint">
      {line}
    </p>
  ))
}

export function LeewayCard() {
  const figures = useLeeway().data?.currencies
  const here = useHere()
  if (!figures?.length) return null
  return (
    <Link to="/reports/leeway" state={here} className="card figures-link home-leeway">
      {figures.map((figure) => (
        <div key={figure.currency}>
          <p className="hint">
            <Title figure={figure} />
          </p>
          <Left figure={figure} />
          <Warnings figure={figure} first />
        </div>
      ))}
    </Link>
  )
}

export function Leeway() {
  const { t } = useTranslation()
  const day = useDay()
  const query = useLeeway()
  const data = query.data
  const link = (i: Item) =>
    i.goal_id
      ? '/budgets#goals'
      : i.account_id && i.kind !== 'planned'
        ? `/accounts/${i.account_id}`
        : i.operation_id
          ? `/operations/${i.operation_id}`
          : '/schedules'
  return (
    <Page title={t('leeway')}>
      <BackLink>
        <Link to="/" className="back">
          <ChevronLeft aria-hidden="true" />
          {t('navHome')}
        </Link>
      </BackLink>
      {!data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          <p className="hint">{t('leewayNote')}</p>
          <div className="columns wide">
            {data.currencies.map((figure) => (
              <Card key={figure.currency} className="tax-block">
                <h2>
                  <Title figure={figure} />
                </h2>
                <Left figure={figure} />
                {!figure.income && <p className="hint">{t('leewayNoIncome')}</p>}
                <Warnings figure={figure} />
                <ul className="tax-lines">
                  {figure.items.map((item, i) => (
                    <li key={i}>
                      <dl>
                        <div>
                          <dt>
                            <Link to={link(item)}>
                              {t(`leewayItem_${item.kind}`, { name: item.name || t('leewayUnnamed') })}
                              {item.date && ` (${day(item.date)})`}
                            </Link>
                          </dt>
                          <dd>{money(item.amount, true)}</dd>
                        </div>
                      </dl>
                    </li>
                  ))}
                </ul>
                <p className="total">
                  <span>{t('leewayTotal')}</span>
                  {money(figure.left)}
                </p>
              </Card>
            ))}
          </div>
          {data.out_of_range?.map((currency) => (
            <p key={currency} className="out-of-range">
              {t('outOfRange', { currency })}
            </p>
          ))}
        </>
      )}
    </Page>
  )
}
