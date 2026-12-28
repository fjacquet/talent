// The curve of one account, on its page and on that of a goal: for who reads the account.
import type { Account } from '../api/queries'
import { useOffline } from '../offline/Offline'
import { NetWorth } from '../reports/NetWorth'

/** level is a line to reach, in the currency of the account. */
export function AccountCurve({ account, level }: { account: Account; level?: { value: string; label: string } }) {
  // The device's copy has no history: nothing is asked without the network.
  return useOffline() ? null : <NetWorth key={account.id} account={account} level={level} />
}
