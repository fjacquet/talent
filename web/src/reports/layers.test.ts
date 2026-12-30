import { expect, test } from 'vitest'
import { D } from '../money/money'
import { layers } from './layers'

const chf = (amount: string) => ({ amount, currency: 'CHF' })
const point = (date: string, balance?: string, securities?: string) => ({
  date,
  ...(balance !== undefined && { balance: chf(balance) }),
  ...(securities !== undefined && { securities: chf(securities) }),
})

test('the accounts are what the securities leave of the balance, every day', () => {
  const points = [
    point('2030-01-01', '1000.00'),
    point('2030-01-02'),
    point('2030-01-03', '1300.30', '300.20'),
    point('2030-01-04', '1000.00', '0.00'),
  ]
  const below = layers(points)!
  expect(below).toEqual([
    { day: '2030-01-01', value: '1000' },
    { day: '2030-01-02', value: undefined },
    { day: '2030-01-03', value: '1000.1' },
    { day: '2030-01-04', value: '1000' },
  ])
  expect(new D(below[2].value!).plus('300.20').eq('1300.30')).toBe(true)
})

test('one line without securities, or once the accounts go below zero', () => {
  expect(layers([point('2030-01-01', '1000.00', '0.00')])).toBeUndefined()
  // An older server, or a copy kept from it, says nothing of securities.
  expect(layers([point('2030-01-01', '1000.00'), point('2030-01-02', '900.00')])).toBeUndefined()
  expect(layers([point('2030-01-01', '1000.00', '300.00'), point('2030-01-02', '200.00', '300.00')])).toBeUndefined()
})
