import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'

export function ControlPage() {
  const { t } = useTranslation()
  return <Page title={t('bankControl')}>{null}</Page>
}
