import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { beforeAll, describe, expect, test, vi } from 'vitest'
import { initI18n } from '../i18n'
import { formatMoney } from '../money/money'
import { Disc } from './Disc'
import { Money } from './Money'

beforeAll(async () => {
  vi.stubGlobal('document', { documentElement: { dataset: {} } })
  await initI18n('fr')
})

// What stands between the tags: React escapes a « < » or « > » of a text or of an attribute.
const text = (html: string) => Array.from(html.matchAll(/>([^<]+)/g), (m) => m[1]).join('').replace(/\s/g, ' ')

describe('Money', () => {
  const render = (value: string, currency: string, signed?: boolean) =>
    renderToStaticMarkup(h(Money, { value, currency, signed }))

  test('writes the decimals of the currency and its code', () => {
    expect(text(render('1234.5', 'CHF'))).toBe('1 234,50 CHF')
    expect(text(render('1200', 'JPY'))).toBe('1 200 JPY')
    expect(render('1234.5', 'CHF')).toContain('<span class="dec">,50</span>')
  })

  test('keeps every digit', () => {
    expect(text(render('123456789012345.67', 'CHF'))).toBe('123 456 789 012 345,67 CHF')
  })

  test('uses a real minus, and a plus only when asked', () => {
    expect(text(render('-48.2', 'EUR'))).toBe('−48,20 EUR')
    expect(text(render('48.2', 'EUR'))).toBe('48,20 EUR')
    expect(text(render('48.2', 'EUR', true))).toBe('+48,20 EUR')
    expect(render('48.2', 'EUR', true)).toContain('money in')
    expect(render('0', 'EUR', true)).not.toContain('money in')
  })

  test('hidden, says neither its digits nor its sign', () => {
    document.documentElement.dataset.amounts = 'hidden'
    expect(render('48.2', 'EUR', true)).toBe(render('-1234.5', 'EUR', true))
    expect(text(render('48.2', 'EUR', true))).toBe('••• EUR')
    expect(formatMoney({ amount: '-1234.5', currency: 'EUR' }, 'fr')).toBe('•••\u00a0EUR')
    delete document.documentElement.dataset.amounts
  })
})

describe('Disc', () => {
  const render = (props: Parameters<typeof Disc>[0]) => renderToStaticMarkup(h(Disc, props))

  test('shows the logo, else the icon, else the initial', () => {
    expect(render({ name: 'shop', logo: '/api/v1/x', icon: 'house' })).toContain('<img')
    const icon = render({ name: 'shop', icon: 'house', color: 'blue' })
    expect(icon).toContain('<svg')
    expect(icon).toContain('disc-blue')
    expect(text(render({ name: 'élan' }))).toBe('É')
  })
})
