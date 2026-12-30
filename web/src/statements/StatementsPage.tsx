// The statements of one account: the ones validated, and the one being checked.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Lock } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { api } from '../api/client'
import { accountsQuery, useRefresh, type Account } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { canEdit } from '../operations/actions'
import { typed, writtenDate } from '../operations/fields'
import { Page } from '../shell/Page'
import { BackLink } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { checkable } from './checkable'

type Statements = components['schemas']['Statements']

export function StatementsPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  const accounts = useQuery(accountsQuery(space.id))
  const account = accounts.data?.accounts.find((a) => a.id === id)
  const statements = useQuery({
    queryKey: ['statements', space.id, id],
    enabled: !!account && account.level !== 'balance',
    queryFn: async () => (await api.GET('/spaces/{space}/accounts/{id}/statements', { params: { path: { space: space.id, id: id! } } })).data!,
  })
  if (accounts.data && (!account || account.level === 'balance')) return <Navigate to="/accounts" replace />
  return (
    <Page title={t('checkWithBank')} eyebrow={account?.name}>
      <BackLink>
        <Link to={`/accounts/${id}`} className="back">
          <ChevronLeft aria-hidden="true" />
          {account?.name ?? t('account')}
        </Link>
      </BackLink>
      {!account || !statements.data ? <Pending queries={[accounts, statements]} /> : <List account={account} data={statements.data} />}
    </Page>
  )
}

function List({ account, data }: { account: Account; data: Statements }) {
  const { t } = useTranslation()
  const draft = data.statements.find((s) => s.state === 'draft')
  const done = data.statements.filter((s) => s.state === 'done')
  return (
    <>
      {draft ? (
        <Card>
          <p>{t('statementOpen', { date: writtenDate(draft.to) })}</p>
          <Link to={`/accounts/${account.id}/statements/${draft.id}`} className="button primary">
            {t('statementResume')}
          </Link>
        </Card>
      ) : checkable(account) ? (
        canEdit(account) && <Open account={account} proposal={data.proposal} />
      ) : (
        <p className="card">{t('error_statement_securities')}</p>
      )}
      <h2>{t('statementsDone')}</h2>
      {done.length === 0 ? (
        <p className="card">{t('statementsNone')}</p>
      ) : (
        <ul className="card list" aria-label={t('statementsDone')}>
          {done.map((s) => (
            <li key={s.id}>
              <Link to={`/accounts/${account.id}/statements/${s.id}`} className="link-row statement-row">
                <Lock aria-hidden="true" />
                <span>
                  {t('statementPeriod', { from: writtenDate(s.from), to: writtenDate(s.to) })}
                  <span className="hint">
                    <Money value={s.closing.amount} currency={s.closing.currency} />
                  </span>
                </span>
                <ChevronRight aria-hidden="true" />
              </Link>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}

function Open({ account, proposal }: { account: Account; proposal: Statements['proposal'] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  // Cash and goods have no bank: what is there is counted.
  const counted = account.type === 'cash' || account.type === 'asset'
  const [to, setTo] = useState(proposal?.to ?? today())
  const [balance, setBalance] = useState(proposal ? typed(proposal.closing.amount, i18n.language) : '')
  const parsed = parseBalanceInput(balance, account.currency)
  const [sent, setSent] = useState(false)
  const bad = sent && 'error' in parsed

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        setSent(true)
        if ('error' in parsed) return
        void run(async () => {
          const { data } = await api.POST('/spaces/{space}/accounts/{id}/statements', {
            params: { path: { space: space.id, id: account.id } },
            body: { to_on: to, closing: parsed.amount },
          })
          await refresh()
          navigate(`/accounts/${account.id}/statements/${data!.id}`)
        })
      }}
    >
      <Card>
        {proposal?.missing && <p role="status">{t('statementMissing')}</p>}
        {proposal && <p className="hint">{t('statementProposed')}</p>}
        <label className="field">
          <span>{t(counted ? 'statementCountedOn' : 'statementEnd')}</span>
          <input type="date" value={to} required onChange={(event) => setTo(event.target.value)} />
        </label>
        <label className="field">
          <span>{t(counted ? 'statementCounted' : 'statementClosing', { currency: account.currency })}</span>
          <input inputMode="decimal" value={balance} required aria-invalid={bad || undefined} onChange={(event) => setBalance(event.target.value)} />
        </label>
        {bad && (
          <p role="alert" className="error">
            {t('statementBadAmount')}
          </p>
        )}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('statementStart')}
        </Button>
      </Card>
    </form>
  )
}
