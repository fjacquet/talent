import { useTranslation } from 'react-i18next'
import { LeewayCard } from '../home/Leeway'
import { Page } from '../shell/Page'
import { Forecast } from './Forecast'
import { Runway } from './Runway'

export function ForecastPage() {
  const { t } = useTranslation()
  return (
    <Page title={t('forecast')}>
      <LeewayCard />
      <Forecast />
      <Runway />
    </Page>
  )
}
