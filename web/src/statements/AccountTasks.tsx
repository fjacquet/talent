import { ChevronRight } from 'lucide-react'
import { Link } from 'react-router'
import { AccountMark } from '../accounts/AccountMark'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { Card } from '../ui/Card'

/** Accounts, each leading to one of its screens and saying what waits there; one sentence when there is none. */
export function AccountTasks({ rows, empty }: { rows: { account: Account; to: string; said?: string }[]; empty: string }) {
  const { space } = useSession()
  if (!rows.length) {
    return (
      <Card className="empty">
        <p>{empty}</p>
      </Card>
    )
  }
  return (
    <ul className="card list fill">
      {rows.map(({ account, to, said }) => (
        <li key={account.id} className="account">
          <Link to={to} className={said ? 'account-link' : 'account-link name-only'}>
            <AccountMark account={account} space={space.id} />
            <span className="name">{account.name}</span>
            {said && <span className="sub">{said}</span>}
            <ChevronRight aria-hidden="true" className="chevron" />
          </Link>
        </li>
      ))}
    </ul>
  )
}
