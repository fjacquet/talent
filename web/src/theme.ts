import { useSyncExternalStore } from 'react'

// How the app looks on this device. public/boot.js applies the stored choices before the first paint.
export type Theme = 'system' | 'light' | 'dark'
export const fonts = ['default', 'legible', 'dyslexic', 'serif'] as const
export type Font = (typeof fonts)[number]
export const menus = ['left', 'top'] as const
export type Menu = (typeof menus)[number]

const listeners = new Set<() => void>()

/** The usual choice leaves no attribute on the page. */
function choose(name: 'theme' | 'font' | 'menu', choice: string, usual: string) {
  if (choice === usual) delete document.documentElement.dataset[name]
  else document.documentElement.dataset[name] = choice
  try {
    localStorage.setItem(`talent.${name}`, choice)
  } catch {
    // Not remembered, but applied.
  }
  listeners.forEach((changed) => changed())
}

export const theme = () => (document.documentElement.dataset.theme ?? 'system') as Theme
export const chooseTheme = (choice: Theme) => choose('theme', choice, 'system')

export const font = () => (document.documentElement.dataset.font ?? 'default') as Font

/** The downloaded families of each font, as styles/fonts.css declares them. */
const files: Record<Font, string[]> = {
  default: [],
  legible: ['Atkinson Hyperlegible'],
  dyslexic: ['OpenDyslexic', 'Talent Digits'],
  serif: [],
}

/** Asks for every file of the chosen font, not only for what this screen writes: it must be there without network. */
export function loadFont() {
  const wanted = files[font()]
  document.fonts.forEach((face) => {
    // A file that does not come leaves the device's font, and is asked for again the next time.
    if (wanted.includes(face.family.replaceAll('"', ''))) void face.load().catch(() => {})
  })
}

export function chooseFont(choice: Font) {
  choose('font', choice, 'default')
  loadFont()
}

export const menu = () => (document.documentElement.dataset.menu ?? 'left') as Menu
export const chooseMenu = (choice: Menu) => choose('menu', choice, 'left')

export const useMenu = () =>
  useSyncExternalStore((changed) => {
    listeners.add(changed)
    return () => void listeners.delete(changed)
  }, menu)
