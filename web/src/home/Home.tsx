import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { AccountMark } from '../accounts/AccountMark'
import { Balance, Positions } from '../accounts/Balance'
import { PensionLine } from '../accounts/Pension'
import { Below } from '../accounts/Minimum'
import { accountsQuery, categoriesQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { Estimate, ImportLink, NetworkLink, useOffline, Waiting } from '../offline/Offline'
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
import { Markets } from './Markets'
import { MonthCard } from './MonthCard'
import { Situation } from './Situation'
import { Expected } from './Expected'
import { LeewayCard } from './Leeway'
import { LastOperations, useToday } from './LastOperations'

const lastOperations = 8
/** How many reminders a phone shows. */
const reminders = 3
/** How far ahead a computer shows what is planned. */
const ahead = 15

export function Home() {
  const { t } = useTranslation()
  const { me, space } = useSession()
  const now = useToday()
  const accounts = useQuery(accountsQuery(space.id))
  const categories = useQuery(categoriesQuery(space.id))
  const offline = useOffline()
  const wide = useWide()
  const toDo = useTodoCount()
  const reminded = useDue(space.id, now)
  const planned = usePlanned(space.id).data?.operations
  const due = wide ? within(planned ?? [], now, ahead) : reminded.slice(0, reminders)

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

  const queries = [accounts, categories]
  if (!accounts.data || !categories.data) {
    return (
      <Page title={space.name} eyebrow={t('hello', { name: me.name })}>
        <Pending queries={queries} />
      </Page>
    )
  }

  // On a computer the column lists the accounts and their balances: the page keeps those to watch.
  const shown = accounts.data.accounts.filter((a) => !a.hidden && !a.closed && a.below)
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
        {wide && !offline && <ProvisionLine />}
        {wide && !offline && <Expected />}
        {wide && shown.length > 0 && (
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
        {wide && <PensionLine data={accounts.data} />}
      </div>
      {/* A column of its own on a computer; on a phone, after the budget. */}
      {!offline && (
        <div className="home-col">
          <MarketBlock accounts={accounts.data.accounts} />
          <Markets />
        </div>
      )}
      <div className="home-col">
        {wide && <MonthCard accounts={accounts.data.accounts} />}
        {due.length > 0 && (
          <Due
            title={t('comingUp')}
            list={due}
            space={space.id}
            today={now}
            accounts={new Map(accounts.data.accounts.map((a) => [a.id, a]))}
            categories={new Map(categories.data.map((c) => [c.id, c]))}
          />
        )}
      </div>
      {/* Across the page on a computer, each on one line. */}
      {wide && (
        <div className="home-col home-ops">
          <LastOperations limit={lastOperations} accounts={accounts.data.accounts} categories={categories.data} />
          {/* Nothing to show takes no room: the way there, on one line. */}
          {due.length === 0 && (
            <p className="home-links">
              <Link to="/schedules">{t('schedules')}</Link>
            </p>
          )}
        </div>
      )}
    </div>
  )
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
