// The movements of securities inside the entry screen of « + »: the same form as on the account's page.
import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Account } from '../api/queries'
import { useSession } from '../auth/session'
import { useOffline } from '../offline/Offline'
import { useUndo } from '../operations/UndoDialog'
import { Button } from '../ui/Button'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { AddHolding } from './AddHolding'
import { portfolioQuery } from './queries'
import { TradeFields, type Shared } from './TradeForm'

type Props = { account: Account; holding?: string; shared: Shared; onDone: () => void }

export function EntryTrade({ account, holding, shared, onDone }: Props) {
  const { t } = useTranslation()
  const { space } = useSession()
  const offline = useOffline()
  const toast = useToast()
  const undo = useUndo()
  const positions = useQuery(portfolioQuery(space.id, account.id))
  // Undefined: not said, and with nothing held yet the adding opens at once.
  const [adding, setAdding] = useState<boolean>()
  const [chosen, setChosen] = useState(holding)
  if (offline) return <p className="card">{t('needsNetwork')}</p>
  if (!positions.data) return <Pending queries={[positions]} />
  // Those held first.
  const list = [...positions.data].sort((a, b) => Number(a.quantity === '0') - Number(b.quantity === '0'))
  return (
    <>
      {list.length ? (
        <TradeFields key={chosen ?? ''} account={account} positions={list} holding={chosen} embedded={{ shared, onSaved: onDone, onNew: () => setAdding(true) }} />
      ) : (
        <Button variant="primary" onPress={() => setAdding(true)}>
          <Plus aria-hidden="true" />
          {t('newHoldingOption')}
        </Button>
      )}
      {(adding ?? !list.length) && (
        <AddHolding
          account={account}
          positions={list}
          onClose={() => setAdding(false)}
          entry={{
            day: shared.day,
            amount: shared.amount,
            onAdded: (id, written) => {
              setAdding(false)
              if (!written) return setChosen(id)
              toast({ message: t('saved'), action: { label: t('undo'), run: undo } })
              onDone()
            },
          }}
        />
      )}
    </>
  )
}
