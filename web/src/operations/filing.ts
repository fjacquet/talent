// Which operations can be changed several at once. Pure: the server refuses the others, the list does not offer them.
import type { Operation } from '../api/client'
import type { Account } from '../api/queries'
import { canEdit } from './actions'

/** The most that one change takes, as the server has it. */
export const most = 1000

/** Not a transfer, nor the money of a movement of securities, nor what a series wrote ahead, which follows it. */
export const tickable = (o: Operation, account?: Pick<Account, 'level' | 'closed'>) =>
  canEdit(account) && !o.transfer && !o.trade && o.state !== 'cancelled' && !(o.state === 'planned' && o.schedule && !o.schedule.apart)

/** What the known names may file: one line, without a category. */
export const unfiled = (o: Operation) => fits(o, 'category') && !o.splits[0].category_id

/** What can become a transfer with `to`: done, of one line and its currency, elsewhere, in no project nor validated statement. */
export const movable = (o: Operation, to: Pick<Account, 'id' | 'currency'>) =>
  o.state === 'posted' && o.status !== 'locked' && !o.project_id && fits(o, 'category') && o.account_id !== to.id && o.amount.currency === to.currency

/** One category is for one line; a project takes the whole operation, in its currency. */
export const fits = (o: Operation, to: 'category' | { currency?: string }) =>
  to === 'category' ? o.splits.length === 1 && o.splits[0].kind === 'category' : !to.currency || o.amount.currency === to.currency
