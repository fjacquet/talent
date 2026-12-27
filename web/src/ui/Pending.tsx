import { useTranslation } from 'react-i18next'
import { Button } from './Button'
import { Card } from './Card'
import { ErrorMessage } from './ErrorMessage'

type Query = { data: unknown; error: unknown; refetch: () => unknown }

/** In place of what has no data yet: shapes while loading, else what went wrong and a way to try again. */
export function Pending({ queries }: { queries: Query[] }) {
  const { t } = useTranslation()
  const failed = queries.find((q) => q.data === undefined && q.error)
  if (failed) {
    return (
      <Card>
        <ErrorMessage error={failed.error} />
        <Button onPress={() => queries.forEach((q) => void q.refetch())}>{t('retry')}</Button>
      </Card>
    )
  }
  return (
    <div className="card loading" role="status">
      <span className="sr-only">{t('loading')}</span>
      <i />
      <i />
      <i />
    </div>
  )
}
