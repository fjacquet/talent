import { useTranslation } from 'react-i18next'
import { useRegisterSW } from 'virtual:pwa-register/react'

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
        <div>
          <p>{t('updateAvailable')}</p>
          <button type="button" onClick={() => void updateServiceWorker()}>
            {t('updateNow')}
          </button>
          <button type="button" onClick={() => setNeedRefresh(false)}>
            {t('updateLater')}
          </button>
        </div>
      )}
    </div>
  )
}
