import { useTranslation } from 'react-i18next'
import { chooseLanguage, type Language } from '../i18n'

/** `compact` hides the word "Language", which the two names say well enough. */
export function LanguageSelect({ compact }: { compact?: boolean }) {
  const { t, i18n } = useTranslation()
  return (
    <label className={compact ? 'language compact' : 'language'}>
      <span>{t('language')}</span>
      <select value={i18n.language} onChange={(event) => void chooseLanguage(event.target.value as Language)}>
        <option value="fr" lang="fr">
          {t('languageFr')}
        </option>
        <option value="en" lang="en">
          {t('languageEn')}
        </option>
      </select>
    </label>
  )
}
