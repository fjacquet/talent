import { describe, expect, test } from 'vitest'
import app from '../App.tsx?raw'
import fr from '../i18n/fr.json'
import { areas, placeOf, unplaced } from './areas'

const paths = [...app.matchAll(/<Route path="(\/[^"*]*)/g)].map((m) => m[1].replace(/:[a-z]+/g, 'x').replace(/(.)\/$/, '$1'))
const free = (path: string) => unplaced.some((to) => path === to || (to !== '/' && path.startsWith(`${to}/`)))

test('every screen of the app is in one area, or serves them all', () => {
  expect(paths.length).toBeGreaterThan(40)
  expect(paths.filter((path) => free(path) === !!placeOf(path))).toEqual([])
})

test('every screen of an area exists, once, under a name', () => {
  const screens = areas.flatMap((area) => area.screens)
  expect(screens.filter(({ to }) => !paths.includes(to.split('#')[0]))).toEqual([])
  expect(new Set(screens.map((s) => s.to)).size).toBe(screens.length)
  expect([...areas, ...screens, ...areas.flatMap((area) => area.actions)].filter(({ label }) => !(label in fr))).toEqual([])
})

describe('the place of an address', () => {
  test.each([
    ['/budgets', '', 'budget', '/budgets'],
    ['/budgets', '#goals', 'budget', '/budgets#goals'],
    ['/goals/x', '', 'budget', '/budgets#goals'],
    ['/reports', '', 'reports', '/reports'],
    ['/reports/leeway', '', 'budget', '/reports/forecast'],
    ['/settings', '', 'settings', undefined],
    ['/settings/payees', '', 'daily', '/settings/payees'],
    ['/schedules/regular', '', 'budget', '/schedules/regular'],
  ])('%s%s', (path, hash, area, screen) => {
    const place = placeOf(path, hash)
    expect([place?.area.id, place?.screen?.to]).toEqual([area, screen])
  })
})
