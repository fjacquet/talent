import i18n from 'i18next'
import { initReactI18next } from 'react-i18next'

/** The languages of the interface, as formats want them: with the country where it changes how figures are written. */
export const languages = ['fr', 'en', 'de-CH', 'it-CH'] as const
export type Language = (typeof languages)[number]

/** As the server and the lists name a language: two letters. */
export type ShortLanguage = 'fr' | 'en' | 'de' | 'it'
export const short = (language: string) => language.slice(0, 2) as ShortLanguage

/** A text that opens a sentence elsewhere, as it stands inside one. German keeps the capitals of its nouns. */
export const inSentence = (text: string, language: string) => (short(language) === 'de' ? text : text.toLocaleLowerCase(language))

/** For dates and times in figures, which English and French write in more than one way. */
export const regional = (language: string) => ({ fr: 'fr-CH', en: 'en-GB' })[language] ?? language

// Each its own file, so that a phone opens with its language alone; the installed app keeps them all.
const texts: Record<Language, () => Promise<{ default: Record<string, string> }>> = {
  fr: () => import('./fr.json'),
  en: () => import('./en.json'),
  'de-CH': () => import('./de.json'),
  'it-CH': () => import('./it.json'),
}

const storageKey = 'talent.language'

const spoken = (tag: string | null) => languages.find((language) => language.slice(0, 2) === tag?.slice(0, 2).toLowerCase())

/** The stored choice wins, then the first browser language we speak, then French. */
export const pickLanguage = (stored: string | null, preferred: readonly string[]): Language =>
  spoken(stored) ?? preferred.map(spoken).find((language) => !!language) ?? 'fr'

// With storage blocked, even reading `localStorage` throws: the choice then lasts until reload.
function storedLanguage() {
  try {
    return localStorage.getItem(storageKey)
  } catch {
    return null
  }
}

async function load(language: Language) {
  if (!i18n.hasResourceBundle(language, 'translation')) i18n.addResourceBundle(language, 'translation', (await texts[language]()).default)
}

/** Ready once the texts of the language are there: nothing is drawn before. */
export async function initI18n(language = pickLanguage(storedLanguage(), navigator.languages)) {
  i18n.on('languageChanged', (chosen) => {
    document.documentElement.lang = chosen
  })
  await i18n.use(initReactI18next).init({
    resources: {},
    lng: language,
    interpolation: { escapeValue: false }, // React already escapes
  })
  await load(language)
}

export async function chooseLanguage(language: Language) {
  try {
    await load(language)
  } catch {
    return // No network, and not an installed app: the language stays.
  }
  try {
    localStorage.setItem(storageKey, language)
  } catch {
    // Not remembered, but the switch below must still happen.
  }
  await i18n.changeLanguage(language)
}
