// Where one checks, on a phone: the totals, each account and what it holds, then the last operations.
// All of it is read from the copy without network, but the securities.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { AccountMark } from '../accounts/AccountMark'
import { sections } from '../accounts/arrange'
import { Balance, Positions, Totals } from '../accounts/Balance'
import { Below } from '../accounts/Minimum'
import { PensionLine } from '../accounts/Pension'
import { heldTotals } from '../accounts/total'
import { accountsQuery, categoriesQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { Estimate, NetworkLink, useOffline } from '../offline/Offline'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Pending } from '../ui/Pending'
import { LastOperations } from './LastOperations'
import { MarketBlock } from './MarketBlock'
import { MonthCard } from './MonthCard'

const lastOperations = 5

export function Check() {
  const { t } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const accounts = useQuery(accountsQuery(space.id))
  const categories = useQuery(categoriesQuery(space.id))
  const data = accounts.data
  // Neither hidden nor closed, as in the menus.
  const groups = sections(data?.accounts ?? []).filter((s) => s.kind === 'group')
  const named = groups.some((s) => s.group)

  return (
    <Page title={t('navCheck')} head={data && <Totals totals={heldTotals(data)} outOfRange={data.totals_out_of_range} unpriced={data.unpriced} />}>
      {!data || !categories.data ? (
        <Pending queries={[accounts, categories]} />
      ) : data.accounts.length === 0 ? (
        <Card className="empty">
          <p>{t('noAccount')}</p>
          <NetworkLink to="/accounts/new" className="button primary">
            {t('createAnAccount')}
          </NetworkLink>
        </Card>
      ) : (
        <>
          <Link to="/operations" state={{ search: true }} className="button plain">
            <Search aria-hidden="true" />
            {t('search')}
          </Link>
          <div className="section-head">
            <h2>{t('navAccounts')}</h2>
            <Link to="/accounts" aria-label={t('allAccounts')}>
              {t('seeAll')}
            </Link>
          </div>
          {groups.map(({ group, accounts }) => (
            <section key={group}>
              {named && <h3>{group || t('noGroup')}</h3>}
              <ul className="card list">
                {accounts.map((account) => (
                  <li key={account.id} className="account">
                    <Link to={`/accounts/${account.id}`} className="account-link">
                      <AccountMark account={account} space={space.id} />
                      <span className="name">{account.name}</span>
                      <Balance currency={account.currency} amount={account.balance?.amount} />
                      <span className="sub">{[t(`type_${account.type}`), !account.in_total && t('excluded')].filter(Boolean).join(' · ')}</span>
                      <Estimate account={account} />
                      <Positions account={account} />
                      <Below account={account} />
                      <ChevronRight aria-hidden="true" className="chevron" />
                    </Link>
                  </li>
                ))}
              </ul>
            </section>
          ))}
          <PensionLine data={data} />
          <MonthCard accounts={data.accounts} />
          {!offline && <MarketBlock accounts={data.accounts} />}
          <LastOperations limit={lastOperations} accounts={data.accounts} categories={categories.data} />
        </>
      )}
    </Page>
  )
}
