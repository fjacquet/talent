// What the page of known names and the filing by them work out, without the network.
import type { components, paths } from '../api/schema'

export type Label = components['schemas']['KnownLabel']
export type Doubt = components['schemas']['Doubt']
type Change = { count: number }
/** What filing by the known names would do. */
export type Forecast = paths['/spaces/{space}/operations/file/preview']['post']['responses'][200]['content']['application/json']

export const labelKey = (l: Label) => `${l.kind} ${l.sense} ${l.label}`

/** The names ticked, for the search that showed them. */
export type Selection = { search: string; ticked: ReadonlyMap<string, Label> }

/** What a new search does not show is not chosen out of sight. */
export const searching = (selection: Selection, search: string): Selection => ({
  search,
  ticked: search.trim() === selection.search.trim() ? selection.ticked : new Map(),
})

export const doubtKey = (d: Doubt) => `${d.payee_id} ${d.sense}`

/** Past operations are only worth a question while some are not in the chosen category. */
export const pastOffered = (d: Doubt) => d.count < d.total

/** The name changes for all, or stays: with this one exception, or with its operations put back. */
export type Choice = 'all' | 'once' | 'back'

/** One decision for each doubt; the past goes along unless its box was unticked. */
export const decisions = (doubts: Doubt[], choice: Choice, unticked: ReadonlySet<string>) =>
  doubts.map((d) => ({
    payee_id: d.payee_id,
    sense: d.sense,
    category_id: d.chosen_category_id,
    known_category_id: d.known_category_id,
    once: choice === 'once',
    back: choice === 'back',
    past: choice === 'all' && pastOffered(d) && !unticked.has(doubtKey(d)),
  }))

/** How many operations are filed otherwise than by the known names. */
export const otherwise = (changes: Change[]) => changes.reduce((sum, c) => sum + c.count, 0)

/** The first changes of a preview are written out, the others counted. */
export function firstChanges<C>(changes: C[], most = 20) {
  return { first: changes.slice(0, most), more: Math.max(0, changes.length - most) }
}
