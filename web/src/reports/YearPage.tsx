// What the pages of one year share: the way back, the year in the address, the head on paper and the
// printing.
import type { UseQueryResult } from '@tanstack/react-query'
import { ChevronLeft, Printer } from 'lucide-react'
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router'
import { dateText } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Pending } from '../ui/Pending'

/** The year of the address; without one the server chooses. */
export const useYear = () => Number(useSearchParams()[0].get('year')) || undefined

type Yearly = { year: number; years: number[]; provisional: boolean; day: string }

type Props<T> = {
  title: string
  query: UseQueryResult<T>
  intro?: ReactNode
  /** Beside the button that prints. */
  actions?: (data: T) => ReactNode
  children: (data: T, day: (d: string) => string) => ReactNode
}

export function YearPage<T extends Yearly>({ title, query, intro, actions, children }: Props<T>) {
  const { t, i18n } = useTranslation()
  const [, setParams] = useSearchParams()
  const field = useId()
  const data = query.data
  const day = (d: string) => dateText(d, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' })

  return (
    <Page title={title}>
      <Link to="/areas/reports" className="back no-print">
        <ChevronLeft aria-hidden="true" />
        {t('areaReports')}
      </Link>
      {!data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          <header className="print-head">
            <h1>{`${title} ${data.year}`}</h1>
          </header>
          {intro}
          <div className="field no-print">
            <label htmlFor={field}>{t('year')}</label>
            <select id={field} value={data.year} onChange={(event) => setParams({ year: event.target.value }, { replace: true })}>
              {data.years.map((y) => (
                <option key={y} value={y}>
                  {y}
                </option>
              ))}
            </select>
          </div>
          {data.provisional && <p>{t('taxProvisional', { date: day(data.day) })}</p>}
          {children(data, day)}
          <div className="actions no-print">
            {actions?.(data)}
            <Button onPress={() => window.print()}>
              <Printer aria-hidden="true" />
              {t('print')}
            </Button>
          </div>
        </>
      )}
    </Page>
  )
}
