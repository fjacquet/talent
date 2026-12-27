import { useTranslation } from 'react-i18next'
import { useRegisterSW } from 'virtual:pwa-register/react'
import { Button } from './ui/Button'

export function UpdatePrompt() {
  const { t } = useTranslation()
  const {
    needRefresh: [needRefresh, setNeedRefresh],
    updateServiceWorker,
  } = useRegisterSW()

  // The live region stays in the page so that screen readers announce what appears in it.
  return (
    <div role="status" className="update">
      {needRefresh && (
        <div className="card">
          <p>{t('updateAvailable')}</p>
          <div className="actions">
            <Button variant="primary" onPress={() => void updateServiceWorker()}>
              {t('updateNow')}
            </Button>
            <Button onPress={() => setNeedRefresh(false)}>{t('updateLater')}</Button>
          </div>
        </div>
      )}
    </div>
  )
}
