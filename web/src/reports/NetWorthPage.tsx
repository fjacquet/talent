import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'
import { NetWorth } from './NetWorth'

export function NetWorthPage() {
  const { t } = useTranslation()
  return (
    <Page title={t('netWorth')}>
      <NetWorth />
    </Page>
  )
}
