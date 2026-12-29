// The accounts with bank lines that wait for someone.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { accountsQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { Page } from '../shell/Page'
import { AccountTasks } from '../statements/AccountTasks'
import { useTodo } from '../todo/useTodo'
import { Pending } from '../ui/Pending'

export function LinesToLink() {
  const { t } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const accounts = useQuery(accountsQuery(space.id))
  const { todo } = useTodo()
  // The reading counts the accounts that one may change, in the order of the accounts page.
  const rows = (todo.data?.lines ?? []).flatMap(({ account_id, count }) => {
    const account = accounts.data?.accounts.find((a) => a.id === account_id)
    return account ? [{ account, to: `/accounts/${account_id}/lines`, said: t('todoLines', { count }) }] : []
  })
  return (
    <Page title={t('bankLines')}>
      {offline ? (
        <p>{t('needsNetwork')}</p>
      ) : !accounts.data || !todo.data ? (
        <Pending queries={[accounts, todo]} />
      ) : (
        <AccountTasks rows={rows} empty={t('nothingToLink')} />
      )}
    </Page>
  )
}
