import type { Compare } from './period'

/** What differs from the plain report, as the texts that say it. */
export function refinements(by: 'category' | 'payee' | 'account', compare: Compare | '', accounts: number | undefined) {
  const said: [string, { count: number }?][] = []
  if (by !== 'category') said.push([by === 'payee' ? 'refinedByPayee' : 'refinedByAccount'])
  if (compare) said.push([compare === 'year' ? 'refinedYear' : 'refinedPrevious'])
  if (accounts !== undefined) said.push(['chosenAccounts', { count: accounts }])
  return said
}
