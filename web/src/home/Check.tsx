import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'

export function Check() {
  const { t } = useTranslation()
  return <Page title={t('navCheck')}>{null}</Page>
}
