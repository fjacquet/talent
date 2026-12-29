// The accounts marked as pension, then what was paid this year into each 3a.
import { useQuery } from '@tanstack/react-query'
import { ChevronRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { accountsQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { NeedsNetwork } from '../offline/Offline'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Pending } from '../ui/Pending'
import { AccountMark } from './AccountMark'
import { sections } from './arrange'
import { Balance, Positions } from './Balance'
import { PaidFigures, PensionLine, usePension } from './Pension'

export function PensionPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery(accountsQuery(space.id))
  const data = query.data
  const list = sections(data?.accounts ?? [])
    .flatMap((s) => s.accounts)
    .filter((a) => a.pension && !a.closed && a.level !== 'balance')
  return (
    <Page title={t('pension')}>
      {!data ? (
        <Pending queries={[query]} />
      ) : !list.length && !data.pension?.length ? (
        <Card className="empty">
          <p>{t('pensionMark')}</p>
        </Card>
      ) : (
        <>
          <PensionLine data={data} />
          {data.pension?.length && list.some((a) => a.in_total) ? <p className="hint">{t('pensionSumOut')}</p> : null}
          {/* A balance alone never says which account is a pension one: it is in the sum, not in the list. */}
          <ul className="card list fill">
            {list.map((account) => (
              <li key={account.id} className="account">
                <Link to={`/accounts/${account.id}`} className="account-link">
                  <AccountMark account={account} space={space.id} />
                  <span className="name">{account.name}</span>
                  <Balance currency={account.currency} amount={account.balance?.amount} />
                  <span className="sub">{t(account.pension === '3a' ? 'pension3a' : 'pension2')}</span>
                  <Positions account={account} />
                  <ChevronRight aria-hidden="true" className="chevron" />
                </Link>
              </li>
            ))}
          </ul>
          {list.some((a) => a.pension === '3a') && (
            <NeedsNetwork>
              <Contributions names={new Map(data.accounts.map((a) => [a.id, a.name]))} />
            </NeedsNetwork>
          )}
        </>
      )}
    </Page>
  )
}

function Contributions({ names }: { names: Map<string, string> }) {
  const query = usePension()
  if (!query.data) return <Pending queries={[query]} />
  return query.data.contributions.map((found) => (
    <Card key={found.accounts.join()}>
      <h2>{found.accounts.map((id) => names.get(id)).join(', ')}</h2>
      <PaidFigures year={query.data.year} found={found} />
    </Card>
  ))
}
