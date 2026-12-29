// Which operations can be changed several at once. Pure: the server refuses the others, the list does not offer them.
import type { Operation } from '../api/client'
import type { Account } from '../api/queries'
import { canEdit } from './actions'

/** The most that one change takes, as the server has it. */
export const most = 1000

/** Not a transfer, nor the money of a movement of securities, nor what a series wrote ahead, which follows it. */
export const tickable = (o: Operation, account?: Pick<Account, 'level' | 'closed'>) =>
  canEdit(account) && !o.transfer && !o.trade && o.state !== 'cancelled' && !(o.state === 'planned' && o.schedule && !o.schedule.apart)

/** One category is for one line; a project takes the whole operation, in its currency. */
export const fits = (o: Operation, to: 'category' | { currency?: string }) =>
  to === 'category' ? o.splits.length === 1 && o.splits[0].kind === 'category' : !to.currency || o.amount.currency === to.currency
