import { api } from '../api/client'
import type { components } from '../api/schema'

export type Alias = components['schemas']['PayeeAlias']
export type Proposal = components['schemas']['AliasProposal']

export const aliasesQuery = (space: string) => ({
  queryKey: ['payeeAliases', space],
  queryFn: async () => (await api.GET('/spaces/{space}/payee-aliases', { params: { path: { space } } })).data!,
})

/** As the server compares names: no case, no accent, no sign. */
const words = (text: string) =>
  text.normalize('NFKD').replace(/\p{Mn}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

/** The starts typed on lines of their own, or after a comma. */
export const startsOf = (text: string) => [...new Set(text.split(/[\n,]/).map(words).filter(Boolean))]

/** Whether a name begins with one of the starts, in whole words, and with no longer one of the other aliases. */
export function begins(name: string, starts: string[], others: string[] = []) {
  const longest = (list: string[]) => Math.max(0, ...list.filter((s) => `${words(name)} `.startsWith(`${s} `)).map((s) => s.length))
  return longest(starts) > longest(others)
}
