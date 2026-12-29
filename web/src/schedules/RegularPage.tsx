import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'

export function RegularPage() {
  const { t } = useTranslation()
  return <Page title={t('regulars')}>{null}</Page>
}
