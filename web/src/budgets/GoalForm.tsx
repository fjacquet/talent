// A savings goal: its target, its date and the account that feeds it.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { AccountCurve } from '../accounts/AccountCurve'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { accountsQuery, useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { inCurrency, parseAmountInput } from '../lib/amountInput'
import { typed } from '../operations/fields'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { goalsQuery, type Goal } from './queries'

export function GoalScreen() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  const accounts = useQuery(accountsQuery(space.id))
  const goals = useQuery({ ...goalsQuery(space.id), enabled: !!id })
  const goal = goals.data?.find((g) => g.id === id)
  const title = id ? (goal?.name ?? t('goal')) : t('newGoal')
  if (!accounts.data || (id && !goals.data)) {
    return (
      <Page title={title}>
        <Pending queries={[accounts, goals]} />
      </Page>
    )
  }
  if (id && !goal) return <Navigate to="/budgets" replace />
  // What the goal counts as saved is the money of its account: of an account of securities the line
  // would add the positions, and pass a target that is not reached.
  const fed = accounts.data.accounts.find((a) => a.id === goal?.account_id && a.level !== 'balance' && a.type !== 'invest')
  return (
    <Page title={title}>
      <Link to="/budgets" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('budgets')}
      </Link>
      {fed && (
        <AccountCurve
          account={fed}
          level={goal!.target.currency === fed.currency ? { value: goal!.target.amount, label: t('curveTarget') } : undefined}
        />
      )}
      <Form key={goal?.id} goal={goal} accounts={accounts.data.accounts.filter((a) => a.level !== 'balance' && (!a.closed || a.id === goal?.account_id))} />
    </Page>
  )
}

function Form({ goal, accounts }: { goal?: Goal; accounts: Account[] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [name, setName] = useState(goal?.name ?? '')
  const [due, setDue] = useState(goal?.due_on ?? '')
  const [chosen, setAccount] = useState(goal?.account_id)
  // A savings account first: the one most often meant.
  const account = accounts.find((a) => a.id === chosen) ?? accounts.find((a) => a.type === 'savings') ?? accounts[0]
  const [target, setTarget] = useState<{ amount: string; was?: string }>(() => {
    if (!goal) return { amount: '' }
    // The account may have changed currency since the goal was set.
    return inCurrency({ amount: typed(goal.target.amount, i18n.language) }, goal.target.currency, account?.currency ?? goal.target.currency)
  })
  if (!account) return <p className="card">{t('noBudgetAccount')}</p>

  async function save() {
    const parsed = parseAmountInput(target.amount, account!.currency, 'income')
    if ('error' in parsed) return // the field says why
    const body = { name, account_id: account!.id, target: parsed.amount, due_on: due || null }
    if (goal) await api.PATCH('/spaces/{space}/goals/{id}', { params: { path: { space: space.id, id: goal.id } }, body })
    else await api.POST('/spaces/{space}/goals', { params: { path: { space: space.id } }, body })
    await refresh()
    navigate('/budgets')
  }

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        void run(save)
      }}
    >
      <Card>
        <Field label={t('name')} value={name} onChange={setName} isRequired maxLength={100} autoComplete="off" />
        <label className="field">
          <span>{t('account')}</span>
          <select
            value={account.id}
            onChange={(event) => {
              const next = accounts.find((a) => a.id === event.target.value)!
              setAccount(next.id)
              setTarget(inCurrency(target, account.currency, next.currency))
            }}
          >
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.name} ({a.currency})
              </option>
            ))}
          </select>
        </label>
        <Field
          label={t('goalTarget', { currency: account.currency })}
          hint={target.was && t('wasAmount', { amount: target.was })}
          value={target.amount}
          onChange={(amount) => setTarget({ ...target, amount })}
          isRequired
          validate={(text) => {
            const parsed = parseAmountInput(text, account.currency, 'income')
            return 'error' in parsed ? (parsed.error === 'minus' ? t('amountSign') : amountError(t, parsed.error, text, account.currency)) : true
          }}
          inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
        />
        <Field label={t('goalDate')} hint={t('optional')} value={due} onChange={setDue} inputProps={{ type: 'date' }} />
      </Card>
      <ErrorMessage error={error} />
      <Button variant="primary" type="submit" isPending={busy}>
        {t('save')}
      </Button>
      {goal && (
        <Button
          variant="link"
          className="danger"
          isDisabled={busy}
          onPress={() =>
            void run(async () => {
              await api.DELETE('/spaces/{space}/goals/{id}', { params: { path: { space: space.id, id: goal.id } } })
              await refresh()
              navigate('/budgets')
            })
          }
        >
          {t('deleteGoal')}
        </Button>
      )}
    </form>
  )
}
