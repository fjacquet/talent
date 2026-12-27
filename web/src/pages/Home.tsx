import { useTranslation } from 'react-i18next'
import { useSession } from '../auth/session'
import { Page } from '../shell/Page'
import { Card } from '../ui/Card'
import { Disc } from '../ui/Disc'

export function Home() {
  const { t } = useTranslation()
  const { me, space } = useSession()
  return (
    <Page title={space.name} eyebrow={t('hello', { name: me.name })}>
      <Card className="empty">
        <Disc icon="piggy-bank" color="green" name={space.name} />
        <h2>{t('emptyTitle')}</h2>
        <p>{t('emptyText')}</p>
      </Card>
    </Page>
  )
}
