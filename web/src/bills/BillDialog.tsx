// A Swiss QR-bill, from a photo, a picture or a PDF, to start an expense.
import { useQuery } from '@tanstack/react-query'
import { Camera, FileText } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { accountsQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { useGone } from '../lib/useGone'
import { remembered } from '../operations/EntryForm'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Drop } from '../ui/Drop'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { useWide } from '../ui/useWide'
import { BillError, billInput, type Bill, type BillStart } from './bill'

export function BillDialog({ preferred, onBill, onClose }: { preferred?: string; onBill: (input: BillStart) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const wide = useWide()
  const accounts = useQuery(accountsQuery(space.id))
  const [several, setSeveral] = useState<Bill[]>()
  const { busy, error, run } = useAction()
  // The dialog may be closed while a file is read.
  const gone = useGone()

  function take(bill: Bill) {
    const input = billInput(bill, accounts.data!.accounts, preferred ?? remembered())
    if (!input) throw new BillError('billNoAccount')
    onBill(input)
  }

  const read = ([file]: File[]) => {
    if (!file) return
    setSeveral(undefined)
    void run(async () => {
      const bills = await (await import('./readFile')).readBills(file)
      if (gone.current) return
      if (bills.length === 1) take(bills[0])
      else setSeveral(bills)
    })
  }

  return (
    <Dialog title={t('billButton')} onClose={onClose}>
      {!accounts.data ? (
        <Pending queries={[accounts]} />
      ) : several ? (
        <>
          <p>{t('billSeveral')}</p>
          <ul className="card list">
            {several.map((bill, i) => (
              <li key={i}>
                <button type="button" className="item bill" onClick={() => void run(async () => take(bill))}>
                  <span>
                    <strong>{bill.creditor}</strong>
                    <small className="hint">{bill.message || bill.reference}</small>
                  </span>
                  {bill.amount && <Money value={bill.amount} currency={bill.currency} />}
                </button>
              </li>
            ))}
          </ul>
        </>
      ) : (
        <>
          {/* A phone has a camera at hand; a computer has the file. */}
          {!wide && <Drop icon={Camera} title={t('billPhoto')} accept="image/*" camera disabled={busy} onFiles={read} />}
          <Drop icon={FileText} title={t(wide ? 'billDrop' : 'billFile')} hint={t('billFormats')} accept="application/pdf,image/*" disabled={busy} onFiles={read} />
          <p className="hint">{t('billPrivate')}</p>
        </>
      )}
      {busy && <p role="status">{t('billReading')}</p>}
      {error instanceof BillError ? (
        <p className="error" role="alert">
          {t(error.problem)}
        </p>
      ) : (
        <ErrorMessage error={error} />
      )}
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
