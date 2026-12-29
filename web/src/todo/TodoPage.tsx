// What is left to do in a session of accounts, in the order in which it is done. Only what there is.
import { useTranslation } from 'react-i18next'
import { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Pending } from '../ui/Pending'
import { TodoSteps } from './TodoSteps'
import { useTodo } from './useTodo'

export function TodoPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const { todo, budgets, count } = useTodo()
  return (
    <Page title={t('todo')}>
      {count === undefined || !books ? (
        <Pending queries={[todo, budgets, ...queries]} />
      ) : count === 0 ? (
        <Card className="empty">
          <h2>{t('todoDone')}</h2>
        </Card>
      ) : (
        <TodoSteps />
      )}
    </Page>
  )
}
