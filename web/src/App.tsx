import { useTranslation } from 'react-i18next'
import { chooseLanguage, type Language } from './i18n'
import { isInstalled, Trial } from './trial/Trial'
import { UpdatePrompt } from './UpdatePrompt'

export function App() {
  const { t, i18n } = useTranslation()
  return (
    <>
      <header>
        <p className="brand">{t('appName')}</p>
        <label>
          {t('language')}
          <select value={i18n.language} onChange={(event) => chooseLanguage(event.target.value as Language)}>
            <option value="fr" lang="fr">
              {t('languageFr')}
            </option>
            <option value="en" lang="en">
              {t('languageEn')}
            </option>
          </select>
        </label>
      </header>
      {/* The icon on iOS starts on the home page: during the trial, the installed app is the trial page. */}
      {isInstalled() || /^\/essai\/?$/.test(location.pathname) ? (
        <Trial />
      ) : (
        <main>
          <h1>{t('title')}</h1>
          <p>{t('intro')}</p>
        </main>
      )}
      <UpdatePrompt />
    </>
  )
}
