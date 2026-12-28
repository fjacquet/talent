import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { ArrowDownLeft, ChevronRight, Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { AccountMark } from '../accounts/AccountMark'
import { Balance, Positions, Totals } from '../accounts/Balance'
import { PensionLine } from '../accounts/Pension'
import { Below } from '../accounts/Minimum'
import { api } from '../api/client'
import { accountsQuery, categoriesQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText, monthOf, today } from '../lib/dateInput'
import { CompleteFrom, Estimate, ImportLink, NetworkLink, useOffline, Waiting } from '../offline/Offline'
import { OperationDays } from '../operations/OperationRow'
import { Due, useDue } from '../schedules/Due'
import { within } from '../schedules/model'
import { usePlanned } from '../schedules/queries'
import { LastBackup } from '../settings/LastBackup'
import { Page } from '../shell/Page'
import { useScreenTitle } from '../shell/useScreenTitle'
import { useTodoCount } from '../todo/useTodo'
import { Card } from '../ui/Card'
import { Disc } from '../ui/Disc'
import { Pending } from '../ui/Pending'
import { useWide } from '../ui/useWide'
import { BudgetBlock } from './BudgetBlock'
import { ProvisionLine } from './ProvisionLine'
import { MarketBlock } from './MarketBlock'
import { monthFigures } from './month'
import { Situation } from './Situation'
import { Expected } from './Expected'
import { LeewayCard } from './Leeway'

const lastOperations = 8
/** How far ahead a computer shows what is planned. */
const ahead = 15

export function Home() {
  const { t, i18n } = useTranslation()
  const { me, space } = useSession()
  const now = useToday()
  const month = monthOf(now)
  const path = { space: space.id }
  const accounts = useQuery(accountsQuery(space.id))
  const categories = useQuery(categoriesQuery(space.id))
  const summary = useQuery({
    queryKey: ['summary', space.id, month.from],
    // A new day does not blank the screen while it is asked for.
    placeholderData: keepPreviousData,
    queryFn: async () => (await api.GET('/spaces/{space}/summary', { params: { path, query: month } })).data!,
  })
  const operations = useQuery({
    queryKey: ['operations', space.id, 'last', now],
    placeholderData: keepPreviousData,
    // Up to today: what is planned for later has not happened.
    queryFn: async () => (await api.GET('/spaces/{space}/operations', { params: { path, query: { to: now, limit: lastOperations } } })).data!,
  })

  const offline = useOffline()
  const wide = useWide()
  const toDo = useTodoCount()
  const reminded = useDue(space.id, now)
  const planned = usePlanned(space.id).data?.operations
  const due = wide ? within(planned ?? [], now, ahead) : reminded

  if (accounts.data?.accounts.length === 0) {
    return (
      <Page title={space.name} eyebrow={t('hello', { name: me.name })}>
        <Waiting />
        <LastBackup lateOnly />
        <Card className="empty">
          <Disc icon="piggy-bank" color="green" name={space.name} />
          <h2>{t('emptyTitle')}</h2>
          <p>{t('emptyText')}</p>
          <NetworkLink to="/accounts/new" className="button primary">
            <Plus aria-hidden="true" />
            {t('createAnAccount')}
          </NetworkLink>
          <ImportLink />
        </Card>
      </Page>
    )
  }

  const queries = [accounts, categories, summary, operations]
  if (!accounts.data || !categories.data || !summary.data || !operations.data) {
    return (
      <Page title={space.name} eyebrow={t('hello', { name: me.name })}>
        <Pending queries={queries} />
      </Page>
    )
  }

  const { spent, received } = monthFigures(summary.data, accounts.data.accounts)
  const name = dateText(month.from, i18n.language, { month: 'long' })
  // On a computer the column lists the accounts and their balances: the page keeps those to watch.
  const shown = accounts.data.accounts.filter((a) => !a.hidden && !a.closed && (!wide || a.below))
  const monthCard = (
    <Link to="/reports" className="card figures-link home-month">
      <p className="hint">{t('spentIn', { month: name })}</p>
      {spent.map((figure, i) => (
        <p key={figure.currency} className="spent">
          {i > 0 && `${t('and')} `}
          <Balance {...figure} emphasis />
        </p>
      ))}
      <p className="recv">
        <ArrowDownLeft aria-hidden="true" />
        {t('receivedLabel')}
        {received.map((figure) => (
          <Balance key={figure.currency} {...figure} />
        ))}
      </p>
      {/* With the figures of the month it speaks of. */}
      <CompleteFrom from={month.from} />
      <p className="more">
        {t('seeReports')}
        <ChevronRight aria-hidden="true" />
      </p>
    </Link>
  )
  return (
    <div className="home">
      <div className="home-alerts">
        <Waiting />
        <LastBackup lateOnly />
        {/* On a phone only: a computer has it in its menu. Its line is kept while it is counted. */}
        {!wide && !offline && toDo !== 0 && (
          <p className="home-links home-todo">{toDo !== undefined && <Link to="/todo">{t('todoCount', { count: toDo })}</Link>}</p>
        )}
      </div>
      <div className="hero home-head situation">
        <HiddenTitle title={space.name} />
        <Situation today={now} accounts={accounts.data} />
      </div>
      <div className="home-col">
        {!offline && <LeewayCard />}
        {!offline && <BudgetBlock today={now} categories={categories.data} />}
        {!offline && <ProvisionLine />}
        {!offline && <Expected />}
        {!offline && !wide && <MarketBlock accounts={accounts.data.accounts} />}
        {!wide && monthCard}
        {shown.length > 0 && (
          <>
            <div className="section-head">
              <h2>{t('navAccounts')}</h2>
              <Link to="/accounts" aria-label={t('allAccounts')}>
                {t('seeAll')}
              </Link>
            </div>
            <ul className="account-grid">
              {shown.map((account) => (
                <li key={account.id} className="account">
                  <Link to={`/accounts/${account.id}`} className="card">
                    <span className="head">
                      <AccountMark account={account} space={space.id} />
                      <span className="name">{account.name}</span>
                    </span>
                    <Balance currency={account.currency} amount={account.balance?.amount} />
                    <Estimate account={account} />
                    <Positions account={account} />
                    <Below account={account} />
                    {!account.in_total && <span className="hint">{t('excluded')}</span>}
                  </Link>
                </li>
              ))}
            </ul>
          </>
        )}
        {!wide && <Totals totals={accounts.data.totals} outOfRange={accounts.data.totals_out_of_range} unpriced={accounts.data.unpriced} />}
        <PensionLine data={accounts.data} />
      </div>
      {/* A column of its own on a computer. */}
      {wide && !offline && (
        <div className="home-col">
          <MarketBlock accounts={accounts.data.accounts} />
        </div>
      )}
      <div className="home-col">
        {wide && monthCard}
        {due.length > 0 && (
          <Due
            title={wide ? t('comingUp') : undefined}
            list={due}
            space={space.id}
            today={now}
            accounts={new Map(accounts.data.accounts.map((a) => [a.id, a]))}
            categories={new Map(categories.data.map((c) => [c.id, c]))}
          />
        )}
      </div>
      {/* Across the page on a computer, each on one line. */}
      <div className="home-col home-ops">
        <div className="section-head">
          <h2>{t('lastOperations')}</h2>
          <Link to="/operations" aria-label={t('allOperations')}>
            {t('seeAll')}
          </Link>
        </div>
        {operations.data.operations.length === 0 ? (
          <Card className="empty">
            <h3>{t('noOperation')}</h3>
            <p>{t('noOperationText')}</p>
          </Card>
        ) : (
          <OperationDays
            operations={operations.data.operations}
            today={now}
            space={space.id}
            accounts={new Map(accounts.data.accounts.map((a) => [a.id, a]))}
            categories={new Map(categories.data.map((c) => [c.id, c]))}
          />
        )}
        {/* Nothing to show takes no room: the way there, on one line. */}
        {due.length === 0 && (
          <p className="home-links">
            <Link to="/schedules">{t('schedules')}</Link>
          </p>
        )}
      </div>
    </div>
  )
}

/** Today, followed past midnight and when the app comes back. */
function useToday() {
  const [day, setDay] = useState(today)
  useEffect(() => {
    const update = () => setDay(today())
    const now = new Date()
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1).getTime()
    // A second late rather than early. The timer of a sleeping phone is caught up by the event.
    const timer = setTimeout(update, midnight - now.getTime() + 1000)
    document.addEventListener('visibilitychange', update)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [day])
  return day
}

// Its own component: it takes the focus once the figures have replaced the loading screen.
function HiddenTitle({ title }: { title: string }) {
  const heading = useScreenTitle(title)
  return (
    <h1 className="sr-only" ref={heading} tabIndex={-1}>
      {title}
    </h1>
  )
}
