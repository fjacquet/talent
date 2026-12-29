import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { toSetAside } from '../budgets/model'
import { ToSetAside } from '../budgets/Provision'
import { goalsQuery } from '../budgets/queries'

/** What the provisions and dated goals ask this month, when they ask something. */
export function ProvisionLine() {
  const { space } = useSession()
  const goals = useQuery(goalsQuery(space.id)).data?.goals
  if (!goals || !toSetAside(goals).length) return null
  return (
    <p className="home-links">
      <Link to="/budgets#goals">
        <ToSetAside goals={goals} />
      </Link>
    </p>
  )
}
