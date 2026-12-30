// The accounts that one may check with the bank, those whose month waits first.
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { accountsQuery } from '../api/queries'
import { sections } from '../accounts/arrange'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { useOffline } from '../offline/Offline'
import { Page } from '../shell/Page'
import { useTodo } from '../todo/useTodo'
import { Pending } from '../ui/Pending'
import { AccountTasks } from './AccountTasks'
import { checkable } from './checkable'

export function ControlPage() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const accounts = useQuery(accountsQuery(space.id))
  const { todo } = useTodo()
  const due = new Map(todo.data?.statements.map((s) => [s.account_id, s.month]))
  const rows = sections(accounts.data?.accounts ?? [])
    .flatMap((s) => s.accounts)
    .filter((a) => checkable(a) && !a.closed && (a.level === 'edit' || a.level === 'holder'))
    .sort((a, b) => Number(due.has(b.id)) - Number(due.has(a.id)))
    .map((account) => {
      const month = due.get(account.id)
      return {
        account,
        to: `/accounts/${account.id}/statements`,
        said: month && t('todoUnchecked', { month: dateText(`${month}-01`, i18n.language, { month: 'long' }) }),
      }
    })
  return (
    <Page title={t('bankControl')}>
      {offline ? (
        <p>{t('needsNetwork')}</p>
      ) : !accounts.data || !todo.data ? (
        <Pending queries={[accounts, todo]} />
      ) : (
        <AccountTasks rows={rows} empty={t('nothingToControl')} />
      )}
    </Page>
  )
}
