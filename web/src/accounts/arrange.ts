// One's own arrangement of the accounts: how they are listed, and how it is sent.
type Arranged = { id: string; group?: string; hidden: boolean; closed: boolean; in_total: boolean }

export type Section<A> = { kind: 'group' | 'hidden' | 'closed'; group: string; accounts: A[] }

const kindOf = (a: Arranged) => (a.closed ? 'closed' : a.hidden ? 'hidden' : 'group')

/** The groups in the order met, then what is hidden, then what is closed. */
export function sections<A extends Arranged>(accounts: A[]): Section<A>[] {
  const found = new Map<string, Section<A>>()
  for (const account of accounts) {
    const kind = kindOf(account)
    const group = kind === 'group' ? (account.group ?? '') : ''
    const key = `${kind} ${group}`
    if (!found.has(key)) found.set(key, { kind, group, accounts: [] })
    found.get(key)!.accounts.push(account)
  }
  const order = { group: 0, hidden: 1, closed: 2 }
  return [...found.values()].sort((a, b) => order[a.kind] - order[b.kind])
}

/** The list with one account moved past its neighbour in its section; the same list at either end. */
export function moved<A extends Arranged>(accounts: A[], id: string, by: -1 | 1): A[] {
  const section = sections(accounts).find((s) => s.accounts.some((a) => a.id === id))!.accounts
  const neighbour = section[section.findIndex((a) => a.id === id) + by]
  if (!neighbour) return accounts
  const self = section.find((a) => a.id === id)!
  return accounts.map((a) => (a === self ? neighbour : a === neighbour ? self : a))
}

/** The whole arrangement, as the API replaces it. */
export const arrangement = (accounts: Arranged[]) =>
  accounts.map((a, position) => ({ account_id: a.id, group: a.group ?? '', position, hidden: a.hidden, in_total: a.in_total }))
