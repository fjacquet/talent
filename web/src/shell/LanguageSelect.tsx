import { useTranslation } from 'react-i18next'
import { chooseLanguage, languages, type Language } from '../i18n'

// Each in its own words: who looks for theirs reads no other.
const names: Record<Language, string> = { fr: 'Français', en: 'English', 'de-CH': 'Deutsch', 'it-CH': 'Italiano' }

/** `compact` hides the word "Language", which the names say well enough. */
export function LanguageSelect({ compact }: { compact?: boolean }) {
  const { t, i18n } = useTranslation()
  return (
    <label className={compact ? 'language compact' : 'language'}>
      <span>{t('language')}</span>
      <select value={i18n.language} onChange={(event) => void chooseLanguage(event.target.value as Language)}>
        {languages.map((language) => (
          <option key={language} value={language} lang={language}>
            {names[language]}
          </option>
        ))}
      </select>
    </label>
  )
}
