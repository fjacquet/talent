import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'
import en from './en.json'
import fr from './fr.json'

export type Language = 'fr' | 'en'

const storageKey = 'talent.language'

const isLanguage = (value: string | null): value is Language => value === 'fr' || value === 'en'

/** The stored choice wins, then the first browser language we speak, then French. */
export function pickLanguage(stored: string | null, preferred: readonly string[]): Language {
  if (isLanguage(stored)) return stored
  return preferred.map((tag) => tag.slice(0, 2).toLowerCase()).find(isLanguage) ?? 'fr'
}

// With storage blocked, even reading `localStorage` throws: the choice then lasts until reload.
function storedLanguage() {
  try {
    return localStorage.getItem(storageKey)
  } catch {
    return null
  }
}

export function initI18n() {
  i18n.on('languageChanged', (language) => {
    document.documentElement.lang = language
  })
  void i18n.use(initReactI18next).init({
    resources: { fr: { translation: fr }, en: { translation: en } },
    lng: pickLanguage(storedLanguage(), navigator.languages),
    interpolation: { escapeValue: false }, // React already escapes
  })
}

export function chooseLanguage(language: Language) {
  try {
    localStorage.setItem(storageKey, language)
  } catch {
    // Not remembered, but the switch below must still happen.
  }
  void i18n.changeLanguage(language)
}
