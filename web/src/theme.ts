import { useSyncExternalStore } from 'react'

// How the app looks on this device. public/boot.js applies the stored choices before the first paint.
export type Theme = 'system' | 'light' | 'dark'
/** What styles/looks.css draws, besides the usual one. */
export const looks = ['rounded', 'ledger', 'plain'] as const
export type Look = (typeof looks)[number]
export const fonts = ['default', 'legible', 'dyslexic', 'serif'] as const
export type Font = (typeof fonts)[number]
export const menus = ['left', 'top'] as const
export type Menu = (typeof menus)[number]
/** What the bar of a phone leads to: the everyday, or everything. */
export type Mode = 'simple' | 'advanced'

/** Chosen by a person rather than for a device: the server keeps it, the device a copy for the first paint. */
export const colors = ['green', 'blue', 'plum', 'terracotta', 'slate'] as const
export type Color = (typeof colors)[number]

const listeners = new Set<() => void>()

/** The usual choice leaves no attribute on the page. */
function choose(name: 'theme' | 'look' | 'font' | 'menu' | 'mode' | 'color' | 'amounts' | 'aliases', choice: string, usual: string) {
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
export function chooseTheme(choice: Theme) {
  choose('theme', choice, 'system')
  paintBrowser()
}

export function chooseColor(choice: Color) {
  choose('color', choice, 'green')
  paintBrowser()
}

/** The bar of the browser takes the colour of the frame, read from the page rather than written twice. */
export function paintBrowser() {
  const frame = getComputedStyle(document.body, '::before').backgroundColor
  if (frame) document.querySelector('meta[name="theme-color"]')?.setAttribute('content', frame)
}

export const look = () => (document.documentElement.dataset.look ?? 'rounded') as Look
export const chooseLook = (choice: Look) => choose('look', choice, 'rounded')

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

const useChoice = <T,>(choice: () => T) =>
  useSyncExternalStore((changed) => {
    listeners.add(changed)
    return () => void listeners.delete(changed)
  }, choice)

export const useMenu = () => useChoice(menu)

const mode = () => (document.documentElement.dataset.mode ?? 'simple') as Mode
export const chooseMode = (choice: Mode) => choose('mode', choice, 'simple')
export const useMode = () => useChoice(mode)

/** From an onlooker, not from an attacker: the page still holds the amounts. Tests without a page show them. */
export const amountsHidden = () => globalThis.document?.documentElement.dataset.amounts === 'hidden'
export const hideAmounts = (hidden: boolean) => choose('amounts', hidden ? 'hidden' : 'shown', 'shown')
export const useAmountsHidden = () => useChoice(amountsHidden)
/** Whether the payees are shown under their alias. The aliases stay, and so does the category they propose. */
const aliasesShown = () => document.documentElement.dataset.aliases !== 'off'
export const showAliases = (shown: boolean) => choose('aliases', shown ? 'on' : 'off', 'on')
export const useAliases = () => useChoice(aliasesShown)
/** What stands for an amount or a quantity while they are hidden. */
export const mask = '•••'
