// The control of the history taken over: per account and month, what agrees with the statements and
// what does not. Each month leads to its list.
import { useQuery } from '@tanstack/react-query'
import { CircleCheck, TriangleAlert } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { add, formatMoney } from '../money/money'
import { Page } from '../shell/Page'
import { Pending } from '../ui/Pending'
import { historyQuery } from './queries'

/** The first and last day of "2026-02". */
export function monthDays(month: string): [string, string] {
  const [y, m] = month.split('-').map(Number)
  return [`${month}-01`, `${month}-${new Date(Date.UTC(y, m, 0)).getUTCDate()}`]
}

export function History() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const check = useQuery(historyQuery(space.id))
  const month = new Intl.DateTimeFormat(i18n.language, { month: 'long', year: 'numeric', timeZone: 'UTC' })
  return (
    <Page title={t('importControl')}>
      <Link to="/import" className="back">
        {t('import')}
      </Link>
      {!check.data || !books ? (
        <Pending queries={[check, ...queries]} />
      ) : check.data.length === 0 ? (
        <p className="hint">{t('controlNone')}</p>
      ) : (
        check.data.map((a) => (
          <section key={a.account_id}>
            <h2>{books.accounts.get(a.account_id)?.name}</h2>
            <ul className="card list months">
              {a.months.map((m) => {
                const [from, to] = monthDays(m.month)
                const list = `/operations?account=${a.account_id}&from=${from}&to=${to}`
                const gap = m.bank && m.talent && add(m.talent, { ...m.bank, amount: m.bank.amount.startsWith('-') ? m.bank.amount.slice(1) : `-${m.bank.amount}` })
                const wrong = m.missing || (!!gap && /[1-9]/.test(gap.amount))
                return (
                  <li key={m.month} data-month={m.month}>
                    <Link to={list}>
                      {wrong || m.unmatched ? <TriangleAlert aria-hidden="true" /> : <CircleCheck aria-hidden="true" />}
                      <span>
                        <strong>{month.format(new Date(`${from}T00:00:00Z`))}</strong>
                        <small className="hint">
                          {m.missing
                            ? t('controlMissing')
                            : !gap
                              ? t('controlNoBalance')
                              : t(wrong ? 'controlGap' : 'controlSame', {
                                  date: dateText(m.date!, i18n.language, { day: 'numeric', month: 'long' }),
                                  talent: formatMoney(m.talent!, i18n.language),
                                  bank: formatMoney(m.bank!, i18n.language),
                                  gap: formatMoney(gap, i18n.language).replace('-', '−'),
                                })}
                        </small>
                      </span>
                    </Link>
                    {m.unmatched > 0 && (
                      <Link to={`${list}&only=unmatched`} className="act">
                        {t('controlUnmatched', { count: m.unmatched })}
                      </Link>
                    )}
                  </li>
                )
              })}
            </ul>
          </section>
        ))
      )}
    </Page>
  )
}
