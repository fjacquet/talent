import type { Account } from '../api/queries'

/** What the bank shows of an account of securities is a value, not a balance: there is nothing to check. */
export const checkable = (account: Pick<Account, 'type'>) => account.type !== 'invest'
