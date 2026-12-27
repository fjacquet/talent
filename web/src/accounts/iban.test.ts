import { readFileSync, statSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { parseBanks, readIban, type Bank } from './iban'

/** An invented IBAN with its check digits right. */
function iban(country: string, account: string) {
  const digits = [...`${account}${country}00`].map((c) => parseInt(c, 36)).join('')
  return country + String(98n - (BigInt(digits) % 97n)).padStart(2, '0') + account
}

const banks: Bank[] = [
  { country: 'CH', codes: ['00762', '00799'], name: 'Banque Exemple', site: 'example.ch' },
  { country: 'FR', codes: ['20041'], name: 'Banque Essai', site: '' },
]

describe('readIban', () => {
  it('reads the official examples, however they are spaced', () => {
    expect(readIban('CH93 0076 2011 6238 5295 7', banks)).toEqual({ country: 'CH', currency: 'CHF', bank: banks[0] })
    expect(readIban('fr1420041010050500013m02606', banks)).toEqual({ country: 'FR', currency: 'EUR', bank: banks[1] })
    expect(readIban('LI21 0881 0000 2324 013A A')).toEqual({ country: 'LI', currency: 'CHF' })
    expect(readIban('LT12 1000 0111 0100 1000')).toEqual({ country: 'LT', currency: 'EUR' })
    expect(readIban('DE89 3704 0044 0532 0130 00')).toEqual({ country: 'DE', currency: 'EUR' })
    expect(readIban('GB29 NWBK 6016 1331 9268 19')).toEqual({ country: 'GB', currency: undefined })
  })

  it('finds a branch, a Liechtenstein account in the Swiss list, and says nothing of an unknown bank', () => {
    expect(readIban(iban('CH', '00799000000000001'), banks)?.bank?.name).toBe('Banque Exemple')
    expect(readIban(iban('LI', '00762000000000001'), banks)?.bank?.name).toBe('Banque Exemple')
    expect(readIban(iban('CH', '00001000000000001'), banks)).toEqual({ country: 'CH', currency: 'CHF' })
    // The same digits in another country are another bank.
    expect(readIban(iban('FR', '00762000000000000000000'), banks)?.bank).toBeUndefined()
  })

  it('refuses wrong check digits, wrong lengths and other numbers', () => {
    for (const text of ['', 'CH94 0076 2011 6238 5295 7', 'CH93 0076 2011 6238', '12-3456-7', iban('CH', '007620000000000012'), iban('FR', '20041000000000000')]) {
      expect(readIban(text, banks), text).toBeUndefined()
    }
  })
})

describe('banks.csv', () => {
  const file = new URL('../../public/banks.csv', import.meta.url)
  const all = parseBanks(readFileSync(file, 'utf8'))
  const find = (country: string, code: string) => all.find((b) => b.country === country && b.codes.includes(code))

  it('is small enough to be precached, and every line is read', () => {
    expect(statSync(file).size).toBeLessThan(100_000)
    expect(all.length).toBe(readFileSync(file, 'utf8').trim().split('\n').length - 1)
    expect(parseBanks('<!doctype html>')).toEqual([])
  })

  it('holds the banks of the lists', () => {
    expect(find('CH', '09000')?.name).toBe('PostFinance AG')
    expect(find('CH', '00767')?.site).toBe('www.bcv.ch')
    // A branch follows its headquarters, and a number given up leads to the new one.
    expect(find('CH', '00110')?.name).toBe('Schweizerische Nationalbank')
    expect(find('CH', '04835')?.name).toBe('UBS Switzerland AG')
    // QR-IIDs never make an account number.
    expect(all.filter((b) => b.country === 'CH').flatMap((b) => b.codes).filter((c) => c >= '30000' && c <= '31999')).toEqual([])
    expect(find('FR', '20041')?.name).toBe('La Banque Postale')
    expect(find('FR', '16806')?.name).toContain('Centre France')
    for (const code of ['17988', '28233']) expect(find('FR', code)?.site).toBe('revolut.com')
    for (const code of ['32500', '70700', '70701']) expect(find('LT', code)?.site).toBe('revolut.com')
    expect(all.filter((b) => b.country === 'US')).toHaveLength(20)
  })
})
