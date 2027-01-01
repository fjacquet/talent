import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { expect, test, vi } from 'vitest'
import { Committed } from './Committed'
import type { Budget, BudgetLine } from './queries'

vi.mock('../ui/useWide', () => ({ useWide: () => true }))
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }))

const line = (side: string, amount: string, unit: string) => ({ side, amount: { amount, currency: 'CHF' }, every: 1, unit, active: true }) as BudgetLine
const text = (...lines: BudgetLine[]) =>
  renderToStaticMarkup(createElement(Committed, { budget: { currency: 'CHF', lines } as Budget, categories: new Map() })).replace(/<[^>]*>/g, '')

test('a month of a yearly or weekly line that falls between two cents is shown', () => {
  expect(text(line('spent', '1000', 'year'))).toContain('83.33')
  expect(text(line('spent', '100', 'week'))).toContain('433.33')
  expect(text(line('spent', '1000', 'year'), line('received', '50', 'month'))).toContain('33.33')
})
