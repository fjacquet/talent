import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'

export function PensionPage() {
  const { t } = useTranslation()
  return <Page title={t('pension')}>{null}</Page>
}
