import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Disc } from '../ui/Disc'

/** A screen that the navigation reaches but that is not built yet. */
export function Soon({ title }: { title: 'navOperations' | 'navAccounts' | 'newOperation' }) {
  const { t } = useTranslation()
  return (
    <Page title={t(title)}>
      <Card className="empty">
        <Disc icon="wrench" name={t(title)} />
        <p>{t('soon')}</p>
      </Card>
    </Page>
  )
}
