import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'

export function LinesToLink() {
  const { t } = useTranslation()
  return <Page title={t('bankLines')}>{null}</Page>
}
