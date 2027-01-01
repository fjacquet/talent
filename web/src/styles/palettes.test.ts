import { readFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { colors } from '../theme'

const sheet = (name: string) => readFileSync(new URL(name, import.meta.url), 'utf8')
const base = sheet('./base.css')

/** The custom properties of a rule, as written. */
const block = (selector: string) => {
  const at = base.indexOf(`${selector} {`)
  expect(at, selector).toBeGreaterThanOrEqual(0)
  return Object.fromEntries([...base.slice(at, base.indexOf('\n}', at)).matchAll(/(--[\w-]+): ([^;]+);/g)].map((m) => [m[1], m[2]]))
}

const luminance = (hex: string) =>
  [0.2126, 0.7152, 0.0722].reduce((sum, weight, i) => {
    const long = hex.length === 4 ? hex.replace(/\w/g, '$&$&') : hex
    const c = parseInt(long.slice(1 + 2 * i, 3 + 2 * i), 16) / 255
    return sum + weight * (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
  }, 0)

const contrast = (a: string, b: string) => {
  const [low, high] = [luminance(a), luminance(b)].sort((x, y) => x - y)
  return (high + 0.05) / (low + 0.05)
}

// What is written on what, anywhere in the app.
const text = [
  ['--text', '--bg'], ['--text', '--card'], ['--text', '--line'],
  ['--muted', '--bg'], ['--muted', '--card'], ['--muted', '--line'],
  ['--link', '--bg'], ['--link', '--card'], ['--link', '--line'],
  ['--on-brand', '--brand'], ['--on-brand-soft', '--brand'], ['--on-accent', '--accent'],
  ['--danger', '--bg'], ['--danger', '--card'], ['--in', '--bg'], ['--in', '--card'],
]
// Edges, marks and the ring of the focus: on the page, and in gold on the frame.
const shapes = [['--border', '--bg'], ['--border', '--card'], ['--link', '--line'], ['--accent', '--brand']]

test.each(colors)('%s is readable in both themes', (color) => {
  const values = { ...block(':root'), ...block(`[data-color='${color}']`) }
  for (const theme of [0, 1]) {
    const of = (name: string) => values[name].match(/#\w+/g)!.at(theme)!
    const value = (name: string) => (values[name].startsWith('light-dark') ? of(name) : values[name])
    for (const [pairs, least] of [[text, 4.5], [shapes, 3]] as const) {
      for (const [ink, ground] of pairs) {
        expect(contrast(value(ink), value(ground)), `${ink} on ${ground}, ${theme ? 'dark' : 'light'}`).toBeGreaterThanOrEqual(least)
      }
    }
  }
})

// The other styles write on the colour of the links, and give the frame the colour of a card.
test.each(colors)('%s: the main button of the other styles is readable', (color) => {
  const inks = sheet('./looks.css').match(/--on-primary: (.+);/)![1].match(/#\w+/g)!
  const grounds = block(`[data-color='${color}']`)['--link'].match(/#\w+/g)!
  for (const theme of [0, 1]) expect(contrast(inks[theme], grounds[theme])).toBeGreaterThanOrEqual(4.5)
})

// A role renamed, or written by hand in a rule, is found here rather than on screen.
test('every colour named is defined, and none of a palette is written in a rule', () => {
  const all = [base, sheet('./screens.css'), sheet('./looks.css'), sheet('./fonts.css')].join('\n')
  const defined = new Set([...all.matchAll(/(--[\w-]+):/g)].map((m) => m[1]))
  // Set from the script.
  for (const name of ['--menubar', '--menu-top', '--menu-left', '--keyboard']) defined.add(name)
  const missing = [...all.matchAll(/var\((--[\w-]+)\)/g)].map((m) => m[1]).filter((name) => !defined.has(name))
  expect(missing).toEqual([])
  for (const color of colors) {
    const frame = block(`[data-color='${color}']`)['--brand'].match(/#\w+/g)!
    for (const hex of frame) expect(sheet('./screens.css'), hex).not.toContain(hex)
  }
})

// A corner written by hand would stay round in the other styles.
test('every corner follows the style', () => {
  const corners = [base, sheet('./screens.css')].flatMap((css) => [...css.matchAll(/border(?:-[a-z]+)*-radius: ([^;]+);/g)].map((m) => m[1]))
  expect(corners.filter((corner) => /px/.test(corner.replaceAll(/calc\(\d+px \* var\(--round\)\)/g, '')))).toEqual([])
})
