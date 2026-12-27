import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { useRegisterSW } from 'virtual:pwa-register/react'
import { Button } from './ui/Button'

export function UpdatePrompt() {
  const { t } = useTranslation()
  // Every window is told of the new version once it is taken: only the one that asked reloads.
  const asked = useRef(false)
  const {
    needRefresh: [needRefresh, setNeedRefresh],
    updateServiceWorker,
  } = useRegisterSW({ onNeedReload: () => asked.current && location.reload() })

  // The live region stays in the page so that screen readers announce what appears in it.
  return (
    <div role="status" className="update">
      {needRefresh && (
        <div className="card">
          <p>{t('updateAvailable')}</p>
          <div className="actions">
            <Button variant="primary" onPress={() => {
                asked.current = true
                void updateServiceWorker()
              }}>
              {t('updateNow')}
            </Button>
            <Button onPress={() => setNeedRefresh(false)}>{t('updateLater')}</Button>
          </div>
        </div>
      )}
    </div>
  )
}
