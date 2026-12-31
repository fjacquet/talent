// What the screen of the transfers to tie is made of; the server says which go together.
import type { components } from '../api/schema'

export type Proposal = components['schemas']['TransferProposal']
export type Side = components['schemas']['TransferSide']

/** What one press may tie, and what needs a look. */
export const sorted = (list: Proposal[]) => ({ sure: list.filter((p) => p.sure), doubts: list.filter((p) => !p.sure) })

/** The pair to send, as it was shown; `right` is the arrival chosen, the only one when it is not said. */
export function pairOf(p: Proposal, right = p.right[0].operation_id) {
  const arrival = p.right.find((side) => side.operation_id === right)!
  return { left: p.left.operation_id, right, versions: [p.left.version, arrival.version] }
}
