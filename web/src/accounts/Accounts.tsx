import { useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowDownUp, ArrowUp, ChevronRight, FileUp, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api } from '../api/client'
import { accountsQuery, useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { Estimate, ImportLink, NetworkLink, useOffline } from '../offline/Offline'
import { Page } from '../shell/Page'
import type { PageAction } from '../shell/PageActions'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { useWide } from '../ui/useWide'
import { AccountMark } from './AccountMark'
import { arrangement, moved, sections } from './arrange'
import { Balance, Positions, Totals } from './Balance'
import { PensionLine } from './Pension'

export function Accounts() {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery(accountsQuery(space.id))
  const refresh = useRefresh()
  const [ordering, setOrdering] = useState(false)
  const offline = useOffline()
  const wide = useWide()
  const { busy, error, run } = useAction()
  const data = query.data
  const list = data?.accounts ?? []
  const found = sections(list)
  const named = found.some((s) => s.kind === 'group' && s.group)

  const move = (id: string, by: -1 | 1) =>
    run(async () => {
      const next = moved(list, id, by)
      if (next === list) return
      await api.PUT('/spaces/{space}/accounts/view', { params: { path: { space: space.id } }, body: { accounts: arrangement(next) } })
      await refresh()
    })

  // An empty family finds both in the page itself.
  const actions: PageAction[] = list.length
    ? [
        { label: t('newAccount'), icon: Plus, to: '/accounts/new', disabled: offline },
        { label: t('import'), icon: FileUp, to: '/import', disabled: offline },
        ...(list.length > 1
          ? [{ label: t(ordering ? 'orderDone' : 'changeOrder'), icon: ArrowDownUp, disabled: offline, onPress: () => setOrdering(!ordering) }]
          : []),
      ]
    : []
  const head = data && <Totals totals={data.totals} outOfRange={data.totals_out_of_range} unpriced={data.unpriced} />

  return (
    <Page title={t('navAccounts')} head={head} actions={actions}>
      {!data ? (
        <Pending queries={[query]} />
      ) : (
        <>
          {list.length === 0 && (
            <Card className="empty">
              <p>{t('noAccount')}</p>
              <NetworkLink to="/accounts/new" className="button primary">
                <Plus aria-hidden="true" />
                {t('newAccount')}
              </NetworkLink>
              <ImportLink />
            </Card>
          )}
          {offline && list.length > 0 && (
            <p className="hint">
              {t('newAccount')}, {t('import')} : {t('needsNetwork')}
            </p>
          )}
          {/* The menu of a phone hides the action that ends it. */}
          {ordering && !wide && (
            <Button isDisabled={offline} onPress={() => setOrdering(false)}>
              <ArrowDownUp aria-hidden="true" />
              {t('orderDone')}
            </Button>
          )}
          <ErrorMessage error={error} />
          {found.map(({ kind, group, accounts }) => {
            const heading = kind === 'hidden' ? t('hiddenAccounts') : kind === 'closed' ? t('closedAccounts') : group || (named ? t('noGroup') : '')
            return (
              <section key={`${kind} ${group}`}>
                {heading && <h2>{heading}</h2>}
                <ul className="card list fill">
                  {accounts.map((account, i) => (
                    <li key={account.id} className="account">
                      <Row account={account} space={space.id} />
                      {ordering && !offline && (
                        <span className="order">
                          {([-1, 1] as const).map((by) => {
                            const Arrow = by < 0 ? ArrowUp : ArrowDown
                            return (
                              // Not disabled at the ends: a disabled button drops the keyboard focus it holds.
                              <button
                                key={by}
                                type="button"
                                className="button plain"
                                aria-label={t(by < 0 ? 'moveUp' : 'moveDown', { name: account.name })}
                                aria-disabled={i === (by < 0 ? 0 : accounts.length - 1)}
                                onClick={() => !busy && move(account.id, by)}
                              >
                                <Arrow aria-hidden="true" />
                              </button>
                            )
                          })}
                        </span>
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            )
          })}
          <PensionLine data={data} />
        </>
      )}
    </Page>
  )
}

function Row({ account, space }: { account: Account; space: string }) {
  const { t } = useTranslation()
  const { balance, cleared_balance: cleared } = account
  const hints = [t(`type_${account.type}`), !account.in_total && !account.closed && t('excluded'), account.closed && t('historyKept')]
  return (
    <Link to={`/accounts/${account.id}`} className="account-link">
      <AccountMark account={account} space={space} />
      <span className="name">{account.name}</span>
      <Balance currency={account.currency} amount={balance?.amount} />
      <span className="sub">{hints.filter(Boolean).join(' · ')}</span>
      <Estimate account={account} />
      <Positions account={account} />
      {cleared && cleared.amount !== balance?.amount && (
        <span className="cleared">
          {t('cleared')} <Balance currency={account.currency} amount={cleared.amount} />
        </span>
      )}
      <ChevronRight aria-hidden="true" className="chevron" />
    </Link>
  )
}
