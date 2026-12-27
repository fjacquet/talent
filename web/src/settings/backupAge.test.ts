import { describe, expect, it } from 'vitest'
import { backupAge } from './backupAge'

const now = Date.parse('2026-12-27T12:00:00Z')
const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString()
// Intl writes no-break spaces.
const age = (at: string | undefined, language: string) => {
  const said = backupAge(at, now, language)
  return said && { ...said, ago: said.ago.replace(/\s/g, ' ') }
}

describe('backupAge', () => {
  it('says nothing where no backup was made', () => expect(age(undefined, 'fr')).toBeNull())
  it('says how long ago', () => {
    expect(age(ago(40), 'fr')).toEqual({ ago: 'il y a 40 min', late: false })
    expect(age(ago(40), 'en')?.ago).toMatch(/^40 min\.? ago$/)
  })
  it('is late from 3 hours', () => {
    expect(age(ago(179), 'fr')?.late).toBe(false)
    expect(age(ago(180), 'fr')).toEqual({ ago: 'il y a 3 h', late: true })
  })
  it('counts days for an old one', () => expect(age(ago(5 * 24 * 60), 'fr')).toEqual({ ago: 'il y a 5 j', late: true }))
  it('never says a moment ahead or none ago', () => expect(age(ago(-10), 'fr')?.ago).toBe('il y a 1 min'))
})
