import { Banknote, ChartLine, CreditCard, House, Landmark, PiggyBank, HandCoins } from 'lucide-react'
import type { Account } from '../api/queries'
import { logoUrl } from '../ui/LogoPicker'

export const typeIcons = { current: Landmark, savings: PiggyBank, cash: Banknote, card: CreditCard, asset: House, invest: ChartLine, loan: HandCoins }

/** The logo of an account, else the sign of its type. Decoration: the name is written next to it. */
export function AccountMark({ account, space }: { account: Account; space: string }) {
  const logo = logoUrl(space, account.logo)
  const Icon = typeIcons[account.type]
  return (
    <span className={logo ? 'mark logo' : 'mark'} aria-hidden="true">
      {logo ? <img src={logo} alt="" /> : <Icon />}
    </span>
  )
}
