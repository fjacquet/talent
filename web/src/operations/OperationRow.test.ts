import i18n from 'i18next'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { MemoryRouter } from 'react-router'
import { beforeAll, describe, expect, test, vi } from 'vitest'
import { initI18n } from '../i18n'
import { OperationRow } from './OperationRow'

beforeAll(() => {
  vi.stubGlobal('document', { documentElement: {} })
  initI18n()
  void i18n.changeLanguage('fr')
})

type Props = Parameters<typeof OperationRow>[0]
const names = new Map([['a', { name: 'Courant' }], ['b', { name: 'Euros' }]]) as Props['accounts']
const categories = new Map([
  ['f', { name: 'Alimentation', icon: 'shopping-basket', color: 'green' }],
  ['g', { name: 'Cadeaux', icon: 'gift', color: 'pink' }],
]) as Props['categories']

const line = (category_id?: string, more = {}) => ({ id: 'l', kind: 'category' as const, category_id, amount: { amount: '-1', currency: 'CHF' }, refund: false, ...more })

function render(more: Partial<Props['operation']>) {
  const operation = {
    id: 'o', account_id: 'a', amount: { amount: '-500', currency: 'CHF' }, state: 'posted', status: 'entered',
    created_by: 'u', version: 1, splits: [line('f')], ...more,
  } as Props['operation']
  const html = renderToStaticMarkup(h(MemoryRouter, null, h(OperationRow, { operation, accounts: names, categories, space: 's' })))
  return { html, text: html.replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ') }
}
const transfer = (counterpart: string, more = {}) => ({ id: 't', state: 'complete' as const, counterpart, ...more })

describe('OperationRow', () => {
  test('payee, then categories and account', () => {
    const { html, text } = render({ payee: 'Marché', splits: [line('f'), line('g'), line('g'), line()] })
    expect(text).toContain('Marché')
    expect(text).toContain('Alimentation et 2 autres · Courant')
    expect(html).toContain('disc-green')
  })

  test('the logo of the payee comes before the icon of the category', () => {
    expect(render({ payee: 'Marché', logo: 'x' }).html).toContain('src="/api/v1/spaces/s/logos/x"')
  })

  test('without a payee the category names the line, and is not said twice', () => {
    expect(render({}).text.match(/Alimentation/g)).toHaveLength(1)
    expect(render({ splits: [line()] }).text).toContain('Sans catégorie')
  })

  test('an exchange says the other account and what arrived', () => {
    const { text, html } = render({ splits: [line()], transfer: transfer('b', { counterpart_amount: { amount: '532.1', currency: 'EUR' } }) })
    expect(text).toContain('Change vers Euros')
    expect(text).toMatch(/Virement · Courant · reçu \+532,10\sEUR/)
    expect(html).toContain('lucide-arrow-left-right')
  })

  test('a hidden other side is said, without any name', () => {
    const { text } = render({ splits: [line()], amount: { amount: '532.1', currency: 'CHF' }, transfer: transfer('not_shared') })
    expect(text).toContain('Virement reçu')
    expect(text).toContain('compte non partagé')
  })

  test('planned is framed and said, cancelled is struck through and said', () => {
    const planned = render({ state: 'planned', status: 'planned' })
    expect(planned.html).toContain('amount planned')
    expect(planned.text).toContain('Prévue')
    const cancelled = render({ state: 'cancelled', status: 'cancelled' })
    expect(cancelled.html).toContain('<s>')
    expect(cancelled.text).toContain('Annulée')
  })
})
