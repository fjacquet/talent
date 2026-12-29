// The budgets of a month, a bar per line, and the savings goals.
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Pencil, Plus } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation, useSearchParams } from 'react-router'
import { useBooks, type Account, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, monthOf, shiftMonth, today } from '../lib/dateInput'
import { writtenDate } from '../operations/fields'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useWide } from '../ui/useWide'
import { D } from '../money/money'
import { Bar } from './Bar'
import { BudgetAnswer } from './BudgetAnswer'
import { BudgetTables } from './BudgetTable'
import { Committed } from './Committed'
import { lineName } from './lineName'
import { Proposals, ThisMonth } from './Provision'
import { elapsed, otherDays, progress, rest, some, tightest, warning } from './model'
import { budgetsQuery, goalsQuery, type Budget, type BudgetLine, type Goal } from './queries'

/** The day looked at: today in this month, else the last day of the month. */
export function dayShown(asked: string | null, now = today()) {
  if (!asked || monthOf(asked).from === monthOf(now).from) return now
  return monthOf(asked).to
}

export function Budgets() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  // In the address, so that coming back from the operations finds the same month.
  const [params, setParams] = useSearchParams()
  const date = dayShown(params.get('date'))
  const step = (by: number) => setParams({ date: shiftMonth(monthOf(date).from, by) }, { replace: true })
  const { books, queries } = useBooks(space.id)
  const budgets = useQuery({ ...budgetsQuery(space.id, date), placeholderData: keepPreviousData })
  const goals = useQuery(goalsQuery(space.id))
  const wide = useWide()

  // « Objectifs » of the menu: the goals, once the page has them.
  const { hash } = useLocation()
  const ready = !!(books && budgets.data && goals.data)
  useEffect(() => {
    if (ready && hash === '#goals') document.getElementById('goals')?.scrollIntoView()
  }, [ready, hash])

  if (!books || !budgets.data || !goals.data) {
    return (
      <Page title={t('budgets')}>
        <Pending queries={[...queries, budgets, goals]} />
      </Page>
    )
  }
  const several = budgets.data.length > 1
  const old = budgets.isPlaceholderData ? 'old' : undefined
  const actions = [
    { label: t('newBudget'), icon: Plus, to: '/budgets/new' },
    { label: t('newGoal'), icon: Plus, to: '/goals/new' },
    ...budgets.data
      .filter((budget) => budget.mine)
      .map((budget) => ({
        label: several ? `${t('change')} : ${budget.name}` : t('change'),
        icon: Pencil,
        to: `/budgets/${budget.id}`,
      })),
  ]
  const head = (
    <>
      <div className="period-nav">
        <Button aria-label={t('previousPeriod')} onPress={() => step(-1)}>
          <ChevronLeft aria-hidden="true" />
        </Button>
        <p aria-live="polite">{dateText(monthOf(date).from, i18n.language, { month: 'long', year: 'numeric' })}</p>
        <Button aria-label={t('nextPeriod')} onPress={() => step(1)}>
          <ChevronRight aria-hidden="true" />
        </Button>
      </div>
      {budgets.data.map((budget) => (
        <div key={budget.id} className={old ? 'budget-answer old' : 'budget-answer'}>
          <BudgetAnswer budget={budget} name={several ? budget.name : undefined} categories={books.categories} />
        </div>
      ))}
    </>
  )
  return (
    <Page title={t('budgets')} head={head} actions={actions}>
      {budgets.data.length === 0 && (
        <Card className="empty">
          <p>{t('noBudget')}</p>
        </Card>
      )}
      {budgets.data.map((budget) => (
        <Committed key={budget.id} budget={budget} name={several ? budget.name : undefined} categories={books.categories} />
      ))}
      <ThisMonth goals={goals.data.goals} />
      <div className={old} aria-busy={budgets.isPlaceholderData}>
        {/* A table to work with on a computer, once the month asked for is there; a list to read on a phone. */}
        {wide && !budgets.isPlaceholderData ? (
          <BudgetTables budgets={budgets.data} date={date} categories={books.categories} />
        ) : (
          budgets.data.map((budget) => <BudgetCard key={budget.id} budget={budget} date={date} categories={books.categories} />)
        )}
      </div>

      <h2 id="goals">{t('goals')}</h2>
      {goals.data.goals.length === 0 && (
        <p>
          <Link to="/goals/new">{t('newGoal')}</Link>
        </p>
      )}
      {goals.data.goals.length > 0 && (
        <>
          {/* What each shared account has left to give, or lacks. */}
          {goals.data.accounts.length > 0 && (
            <ul className="card list lines">
              {goals.data.accounts.map(({ account_id, balance, set_aside, left }) => (
                <li key={account_id}>
                  <span>
                    {t('goalAccount', { account: books.accounts.get(account_id)?.name })}{' '}
                    {new D(left.amount).isNegative() ? (
                      <span className="goal-short">
                        {t('goalMissing')} <Money value={new D(left.amount).abs().toString()} currency={left.currency} /> {t('goalMissingOn')}
                      </span>
                    ) : (
                      <strong>
                        {t('goalRest')} <Money value={left.amount} currency={left.currency} />
                      </strong>
                    )}
                    <small className="hint">
                      {t('goalBalance')} <Money value={balance.amount} currency={balance.currency} />, {t('goalDivided')}{' '}
                      <Money value={set_aside.amount} currency={set_aside.currency} />
                    </small>
                  </span>
                </li>
              ))}
            </ul>
          )}
          <ul className="card list budget-lines fill" aria-labelledby="goals">
            {goals.data.goals.map((goal) => (
              <GoalRow
                key={goal.id}
                goal={goal}
                account={books.accounts.get(goal.account_id)}
                shared={goals.data.accounts.some((a) => a.account_id === goal.account_id)}
              />
            ))}
          </ul>
        </>
      )}
      <Proposals goals={goals.data.goals} />
    </Page>
  )
}

function BudgetCard({ budget, date, categories }: { budget: Budget; date: string; categories: Map<string, Category> }) {
  const { t } = useTranslation()
  const list = (line: string) => `/operations?${new URLSearchParams({ budget: budget.id, line, date })}`
  const coming = some(budget.outside_planned)
  const outside = some(budget.outside) || coming ? budget.outside : undefined
  // Over the period of the monthly lines, which the server counts this over.
  const days = otherDays(budget.month, monthOf(date))
  return (
    <section className="budget" aria-label={budget.name}>
      <div className="section-head">
        <h2>{budget.name}</h2>
      </div>
      <ul className="card list budget-lines">
        {tightest(budget.lines).map((line) => (
          <li key={line.id}>
            <Link to={list(line.id)}>
              <LineStatus line={line} name={lineName(line, categories, t)} date={date} />
            </Link>
          </li>
        ))}
        {outside && (
          <li>
            <Link to={list('none')}>
              <span className="name">{t('outsideBudget')}</span>
              <Money value={outside.amount} currency={outside.currency} />
              {coming && <StillPlanned value={coming} />}
              {days && <span className="hint">{periodText(days)}</span>}
            </Link>
          </li>
        )}
      </ul>
    </section>
  )
}

function LineStatus({ line, name, date }: { line: BudgetLine; name: string; date: string }) {
  const { t } = useTranslation()
  const state = warning(line)
  // Of what is spent, what is left once the planned is paid too, as on the home page.
  const left = line.left && (line.side === 'spent' && line.spent ? rest(line) : new D(line.left.amount))
  const counted = line.side === 'spent' && some(line.planned)
  const coming = line.active && some(line.planned)
  const days = otherDays(line, monthOf(date))
  return (
    <>
      <span className="name">{name}</span>
      <span>
        {line.spent ? <Money value={line.spent.amount} currency={line.spent.currency} /> : '—'}
        <span className="hint"> / </span>
        <Money value={line.amount.amount} currency={line.amount.currency} />
      </span>
      <Bar share={progress(line) ?? 0} mark={elapsed(line.from, line.to, today())} over={state} />
      <span className={state === 'over' || (line.side === 'spent' && left?.isNegative()) ? 'left over' : 'left'}>
        {!line.active && t('lineInactive')}
        {line.active && left && line.side === 'spent' && (
          <>
            {t(left.isNegative() ? 'overBy' : 'leftToSpend')} <Money value={left.abs().toString()} currency={line.amount.currency} />
            {counted && `, ${t('plannedIncluded')}`}
          </>
        )}
        {line.active && left && line.side === 'received' && (
          <>
            {t(left.isNegative() ? 'receivedMore' : 'leftToReceive')} <Money value={left.abs().toString()} currency={line.amount.currency} />
          </>
        )}
      </span>
      {coming && <StillPlanned value={coming} />}
      {/* A period that is not the month shown is said. */}
      <span className="hint">
        {days && periodText(days)}
        {line.carried && !new D(line.carried.amount).isZero() && (
          <>
            {' '}
            {t('carried')} <Money value={line.carried.amount} currency={line.carried.currency} signed />
          </>
        )}
      </span>
    </>
  )
}

const periodText = ({ from, to }: { from: string; to: string }) => `${writtenDate(from)} – ${writtenDate(to)}`

function StillPlanned({ value }: { value: { amount: string; currency: string } }) {
  const { t } = useTranslation()
  return (
    <span className="left">
      {t('stillPlannedLine')} <Money value={value.amount} currency={value.currency} />
    </span>
  )
}

// shared: the account is divided or short, so its pace says nothing of this goal.
function GoalRow({ goal, account, shared }: { goal: Goal; account?: Account; shared: boolean }) {
  const { t, i18n } = useTranslation()
  const share = goal.saved ? new D(goal.saved.amount).div(goal.target.amount).toNumber() : 0
  const month = (date: string) => dateText(date, i18n.language, { month: 'long', year: 'numeric' })
  return (
    <li>
      <Link to={`/goals/${goal.id}`}>
        <span className="name">{goal.name}</span>
        <span>
          {goal.saved ? <Money value={goal.saved.amount} currency={goal.saved.currency} /> : '—'}
          <span className="hint"> / </span>
          <Money value={goal.target.amount} currency={goal.target.currency} />
        </span>
        {!goal.undivided && <Bar share={Math.max(share, 0)} />}
        <span className="left">
          {account && account.currency !== goal.target.currency ? (
            t('goalCurrency')
          ) : goal.undivided ? (
            t('goalUndivided')
          ) : goal.set_this_month && !goal.reached ? (
            t('setThisMonth')
          ) : goal.reached ? (
            t('goalReached')
          ) : goal.late ? (
            t('goalLate', { date: writtenDate(goal.due_on!) })
          ) : goal.monthly ? (
            <>
              <Money value={goal.monthly.amount} currency={goal.monthly.currency} /> {t('perMonths', { count: goal.months })}
            </>
          ) : goal.arrival_on ? (
            t('arrivalAbout', { month: month(goal.arrival_on) })
          ) : (
            !shared && t('noArrival')
          )}
        </span>
        <span className="hint">
          {account?.name}
          {goal.every_months && ` · ${t('everyMonths', { count: goal.every_months })} · ${writtenDate(goal.due_on!)}`}
        </span>
      </Link>
    </li>
  )
}
