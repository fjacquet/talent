// A savings goal: its target, its date and the account that feeds it.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation, useNavigate, useParams } from 'react-router'
import { AccountCurve } from '../accounts/AccountCurve'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { accountsQuery, useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { inCurrency, parseAmountInput } from '../lib/amountInput'
import { D } from '../money/money'
import { typed } from '../operations/fields'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { toTake, type Proposal } from './model'
import { ProvisionGestures } from './Provision'
import { goalsQuery, type Goal } from './queries'

export function GoalScreen() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  const accounts = useQuery(accountsQuery(space.id))
  const goals = useQuery(goalsQuery(space.id))
  const goal = goals.data?.goals.find((g) => g.id === id)
  // A provision proposed from a repeating operation.
  const proposed = useLocation().state as Proposal | null
  const title = id ? (goal?.name ?? t('goal')) : t('newGoal')
  if (!accounts.data || !goals.data) {
    return (
      <Page title={title}>
        <Pending queries={[accounts, goals]} />
      </Page>
    )
  }
  if (id && !goal) return <Navigate to="/budgets" replace />
  // What the goal counts as saved is the money of its account: of an account of securities the line
  // would add the positions, and pass a target that is not reached.
  const fed = accounts.data.accounts.find((a) => a.id === goal?.account_id && a.level !== 'balance' && a.type !== 'invest' && a.type !== 'loan')
  return (
    <Page title={title}>
      <Link to="/budgets" className="back">
        <ChevronLeft aria-hidden="true" />
        {t('budgets')}
      </Link>
      <div className={fed ? 'columns wide' : 'stack'}>
      {fed && (
        <div className="stack">
          <AccountCurve
            account={fed}
            // The line of the target only where the goal counts the whole balance.
            level={
              goal!.target.currency === fed.currency && !goal!.every_months && !goal!.set_aside && !goal!.undivided
                ? { value: goal!.target.amount, label: t('curveTarget') }
                : undefined
            }
          />
        </div>
      )}
        <div className="stack">
        {goal?.every_months && <ProvisionGestures goal={goal} />}
        {/* A gesture changes what the form started from. */}
        <Form key={goal && `${goal.id}:${goal.version}`} proposed={id ? undefined : (proposed ?? undefined)} goal={goal} goals={goals.data.goals} accounts={accounts.data.accounts.filter((a) => a.level !== 'balance' && (!a.closed || a.id === goal?.account_id))} />
        </div>
      </div>
    </Page>
  )
}

function Form({ goal, proposed, goals, accounts }: { goal?: Goal; proposed?: Proposal; goals: Goal[]; accounts: Account[] }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [name, setName] = useState(goal?.name ?? proposed?.name ?? '')
  const [due, setDue] = useState(goal?.due_on ?? proposed?.due ?? '')
  const [every, setEvery] = useState(String(goal?.every_months ?? proposed?.every ?? ''))
  const [chosen, setAccount] = useState(goal?.account_id)
  // A savings account first: the one most often meant.
  // Of a proposal, one in its currency: the savings, else the account that pays.
  const fit = proposed ? accounts.filter((a) => a.currency === proposed.amount.currency) : accounts
  const account =
    accounts.find((a) => a.id === chosen) ??
    fit.find((a) => a.type === 'savings') ??
    fit.find((a) => a.id === proposed?.account) ??
    accounts[0]
  const [target, setTarget] = useState<{ amount: string; was?: string }>(() => {
    if (!goal) return { amount: proposed ? typed(proposed.amount.amount, i18n.language) : '' }
    // The account may have changed currency since the goal was set.
    return inCurrency({ amount: typed(goal.target.amount, i18n.language) }, goal.target.currency, account?.currency ?? goal.target.currency)
  })
  // What is set aside is of one account: typed for one, it says nothing of another.
  const [kept, setAside] = useState<{ of?: string; amount: string; was?: string }>(() => {
    if (!goal?.set_aside) return { amount: '' }
    const was = { of: goal.account_id, amount: typed(goal.set_aside.amount, i18n.language) }
    return inCurrency(was, goal.set_aside.currency, account?.currency ?? goal.set_aside.currency)
  })
  if (!account) return <p className="card">{t('noBudgetAccount')}</p>
  const aside = kept.of === account.id ? kept : { amount: '', was: undefined }
  // The other goals of this person on the account, and what the balance has left beside them.
  const others = goals.filter((g) => g.id !== goal?.id && g.account_id === account.id && g.target.currency === account.currency)
  // An amount that does not read yet counts for nothing.
  const read = (text: string) => {
    const parsed = parseAmountInput(text, account.currency, 'income')
    return 'error' in parsed ? undefined : new D(parsed.amount.amount)
  }
  const here = read(aside.amount) ?? new D(0)
  const left = account.balance && others.reduce((rest, g) => rest.minus(g.set_aside?.amount ?? 0), new D(account.balance.amount)).minus(here)
  const take = left && toTake(left, read(target.amount), here)

  const amountRule = (text: string) => {
    const parsed = parseAmountInput(text, account.currency, 'income')
    return 'error' in parsed ? (parsed.error === 'minus' ? t('amountSign') : amountError(t, parsed.error, text, account.currency)) : true
  }

  async function save() {
    const parsed = parseAmountInput(target.amount, account!.currency, 'income')
    if ('error' in parsed) return // the field says why
    const set = aside.amount.trim() ? parseAmountInput(aside.amount, account!.currency, 'income') : undefined
    if (set && 'error' in set) return
    const body = { name, account_id: account!.id, target: parsed.amount, due_on: due || null, set_aside: set?.amount ?? null, every_months: every ? Number(every) : null }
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
          validate={amountRule}
          inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
        />
        <Field
          label={t('goalAside', { currency: account.currency })}
          hint={aside.was ? t('wasAmount', { amount: aside.was }) : t(every ? 'goalAsideProvision' : others.length ? 'goalAsideShared' : 'goalAsideAlone')}
          value={aside.amount}
          onChange={(amount) => setAside({ of: account.id, amount })}
          validate={(text) => !text.trim() || amountRule(text)}
          inputProps={{ name: 'set_aside', inputMode: 'decimal', autoComplete: 'off' }}
        />
        {left &&
          (left.isNegative() ? (
            <p>
              {t('goalMissing')} <Money value={left.abs().toString()} currency={account.currency} /> {t('goalMissingOn')}
            </p>
          ) : (
            <p>
              {t('goalToDivide')} <Money value={left.toString()} currency={account.currency} />{' '}
              {take && (
                <Button
                  variant="link"
                  onPress={(event) => {
                    // The button goes once taken: the field takes the focus it held.
                    event.target.closest('form')?.querySelector<HTMLInputElement>('[name="set_aside"]')?.focus()
                    setAside({ of: account.id, amount: typed(here.plus(take).toString(), i18n.language) })
                  }}
                >
                  {t('goalTake')} <Money value={take.toString()} currency={account.currency} />
                </Button>
              )}
            </p>
          ))}
        <Field
          label={t('goalEvery')}
          hint={t('goalEveryHint')}
          value={every}
          onChange={setEvery}
          validate={(text) => !text || (/^[0-9]+$/.test(text) && +text >= 1 && +text <= 120) || t('goalEveryError')}
          inputProps={{ inputMode: 'numeric', autoComplete: 'off' }}
        />
        <Field label={t('goalDate')} hint={every ? undefined : t('optional')} value={due} onChange={setDue} isRequired={!!every} inputProps={{ type: 'date' }} />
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
