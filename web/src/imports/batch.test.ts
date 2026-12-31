import { describe, expect, it } from 'vitest'
import { byPeriod, needsLooking, together, type Outcome, type Preview } from './model'

describe('several files', () => {
  it('are taken oldest first, those with no period first, by name', () => {
    const files = [{ name: 'c.xml' }, { name: 'a.xml', from: '2026-03-01' }, { name: 'z.xml', from: '2021-01-01' }, { name: 'b.csv' }]
    expect(byPeriod(files).map((f) => f.name)).toEqual(['b.csv', 'c.xml', 'z.xml', 'a.xml'])
  })

  it('stop at the first doubt, and only there', () => {
    const fine: Preview = { accounts: [{ key: 'a', currency: 'CHF', account_id: 'x' }], counts: { new: 3, known: 2, ignored: 1 } }
    expect(needsLooking(fine)).toBe(false)
    const doubts: Preview[] = [
      { accounts: [{ key: 'a', currency: 'CHF', account_id: null }] },
      { counts: { check: 1 } },
      { counts: { rejected: 1 } },
      { edge_day: 1 },
      // A position to create is shown before anything is written.
      { positions: [{ account_key: '', name: 'X', currency: 'CHF' }] },
      { unlinked: 1 },
      { waiting: 1 },
      { accounts: [{ key: '', currency: 'CHF', account_id: 'x', unsure: true }] },
    ]
    for (const doubt of doubts)
      expect(needsLooking({ ...fine, ...doubt })).toBe(true)
  })

  it('are told as one, with nothing lost', () => {
    const one = (added: number, date: string): Outcome => ({
      taken: { id: date, file_name: date, added, linked: 1, known: 0, ignored: 1, rejected: 0 },
      result: { id: date, added, linked: 1, known: 0, ignored: 1, rejected: 0, uncategorised: 2, awaiting: 1,
        accounts: [{ account_id: 'a', date, bank: { amount: '1', currency: 'CHF' }, talent: { amount: '1', currency: 'CHF' } }] },
      reasons: { pending: 1 },
    })
    const all = together(together(undefined, one(2, '2026-01-31')), one(3, '2026-02-28'))
    expect(all.files).toBe(2)
    expect(all.gaps).toBe(0)
    expect(all.taken).toMatchObject({ added: 5, linked: 2, ignored: 2 })
    expect(all.reasons).toEqual({ pending: 2 })
    expect(all.result).toMatchObject({ uncategorised: 4, awaiting: 2 })
    expect(all.result!.accounts.map((a) => a.date)).toEqual(['2026-02-28'])
  })

  it('count the files that ended apart from the bank, even when a later one made it up', () => {
    const file = (talent: string): Outcome => ({
      taken: { id: talent, file_name: talent, added: 1, linked: 0, known: 0, ignored: 0, rejected: 0 },
      result: { id: talent, added: 1, linked: 0, known: 0, ignored: 0, rejected: 0, uncategorised: 0, awaiting: 0,
        accounts: [{ account_id: 'a', date: '2026-01-31', bank: { amount: '10.00', currency: 'CHF' }, talent: { amount: talent, currency: 'CHF' } }] },
    })
    expect(together(together(together(undefined, file('9.00')), file('10.00')), file('10.00')).gaps).toBe(1)
  })
})

it('gives no figure for the refused money of several files, which may overlap', () => {
  const one = (amount?: string): Outcome => ({
    taken: { id: 'x', file_name: 'x', added: 0, linked: 0, known: 0, ignored: 0, rejected: 1 },
    result: { id: 'x', added: 0, linked: 0, known: 0, ignored: 0, rejected: 1, uncategorised: 0, awaiting: 0, accounts: [], ...(amount && { missing: [{ amount, currency: 'CHF' }] }) },
  })
  const both = together(one('120'), one())
  expect(both.lacking).toBe(true)
  expect(both.result!.missing).toBeUndefined()
  expect(together(one(), one()).lacking).toBeFalsy()
})
