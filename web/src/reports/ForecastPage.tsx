import { useTranslation } from 'react-i18next'
import { Page } from '../shell/Page'
import { Forecast } from './Forecast'

export function ForecastPage() {
  const { t } = useTranslation()
  return (
    <Page title={t('forecast')}>
      <Forecast />
    </Page>
  )
}
