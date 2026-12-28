// What the page of a loan shows: what is due, the next instalment, the table, and its two forms.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { canEdit } from '../operations/actions'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import type { Loan } from './model'
import { RecordForm } from './RecordForm'
import { TermsForm } from './TermsForm'

export const loanQuery = (space: string, id: string) => ({
  queryKey: ['loan', space, id],
  queryFn: async () => (await api.GET('/spaces/{space}/accounts/{id}/loan', { params: { path: { space, id } } })).data!,
})

/** How many rows the table shows before all are asked for. */
const first = 12

export function LoanPanel({ account, accounts }: { account: Account; accounts: Account[] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const query = useQuery(loanQuery(space.id, account.id))
  const [dialog, setDialog] = useState<'terms' | 'record'>()
  const [all, setAll] = useState(false)
  const loan = query.data
  const day = (date: string) => dateText(date, i18n.language, { day: 'numeric', month: 'short', year: 'numeric' })
  const next = loan?.rows[0]
  const holder = account.level === 'holder' && !account.closed
  const done = async () => {
    setDialog(undefined)
    await refresh()
  }
  return (
    <section aria-labelledby="loan">
      <h2 id="loan">{t('loan')}</h2>
      {!loan ? (
        <Pending queries={[query]} />
      ) : !loan.terms ? (
        <Card>
          <p>{t('loanNoTerms')}</p>
          {holder && (
            <Button variant="primary" onPress={() => setDialog('terms')}>
              {t('loanSetTerms')}
            </Button>
          )}
        </Card>
      ) : (
        <>
          <Card>
            {loan.never_repaid && <p role="alert">{t('loanNeverRepaid')}</p>}
            {next ? (
              <>
                <h3>{t('loanNext', { date: day(next.day) })}</h3>
                <dl className="loan-facts">
                  <Fact name={t('loanPayment')} money={next.payment} />
                  <Fact name={t('loanInterest')} money={next.interest} />
                  <Fact name={t('loanCapital')} money={next.capital} />
                  {/[1-9]/.test(next.insurance.amount) && <Fact name={t('loanInsurance')} money={next.insurance} />}
                  <div>
                    <dt>{t('loanEnd')}</dt>
                    <dd>{loan.end_on ? day(loan.end_on) : t('loanNoEnd')}</dd>
                  </div>
                  {loan.interest_left && <Fact name={t('loanInterestLeft')} money={loan.interest_left} />}
                </dl>
              </>
            ) : (
              !loan.never_repaid && <p>{t('loanNothingDue')}</p>
            )}
            <div className="actions">
              {next && canEdit(account) && (
                <Button variant="primary" onPress={() => setDialog('record')}>
                  {t('loanRecord')}
                </Button>
              )}
              {holder && <Button onPress={() => setDialog('terms')}>{t('loanChangeTerms')}</Button>}
            </div>
          </Card>
          {loan.rows.length > 0 && <Table rows={all ? loan.rows : loan.rows.slice(0, first)} currency={account.currency} day={day} />}
          {!all && loan.rows.length > first && (
            <Button variant="link" onPress={() => setAll(true)}>
              {t('loanAll', { count: loan.rows.length })}
            </Button>
          )}
        </>
      )}
      {dialog === 'terms' && loan && <TermsForm account={account} accounts={accounts} terms={loan.terms} onClose={() => setDialog(undefined)} onDone={done} />}
      {dialog === 'record' && loan?.terms && <RecordForm account={account} accounts={accounts} loan={loan} onClose={() => setDialog(undefined)} onDone={done} />}
    </section>
  )
}

function Fact({ name, money }: { name: string; money: { amount: string; currency: string } }) {
  return (
    <div>
      <dt>{name}</dt>
      <dd>
        <Money value={money.amount} currency={money.currency} />
      </dd>
    </div>
  )
}

function Table({ rows, currency, day }: { rows: Loan['rows']; currency: string; day: (date: string) => string }) {
  const { t } = useTranslation()
  const insured = rows.some((r) => /[1-9]/.test(r.insurance.amount))
  const columns = [
    ['payment', t('loanPayment')],
    ['interest', t('loanInterest')],
    ['capital', t('loanCapital')],
    ...(insured ? [['insurance', t('loanInsurance')]] : []),
    ['remaining', t('loanRemaining')],
  ] as [keyof Omit<Loan['rows'][number], 'day'>, string][]
  const caption = `${t('loanTable')} (${currency})`
  return (
    // A region that scrolls sideways on a phone is reached by the keyboard.
    <div className="card loan-table" role="region" aria-label={caption} tabIndex={0}>
      <table>
        <caption>{caption}</caption>
        <thead>
          <tr>
            <th scope="col">{t('date')}</th>
            {columns.map(([key, name]) => (
              <th key={key} scope="col">
                {name}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.day}>
              <th scope="row">{day(r.day)}</th>
              {columns.map(([key]) => (
                <td key={key}>
                  <Money value={r[key].amount} currency={currency} bare />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
