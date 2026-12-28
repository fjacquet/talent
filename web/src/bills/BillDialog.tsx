// A Swiss QR-bill, from a picture of it or from the text of its code, to start an expense.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { accountsQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { useGone } from '../lib/useGone'
import { remembered } from '../operations/EntryForm'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import { billInput, parseBill, type BillStart } from './bill'

type Failure = 'billUnreadable' | 'billNotABill' | 'billNoAccount'

export function BillDialog({ preferred, onBill, onClose }: { preferred?: string; onBill: (input: BillStart) => void; onClose: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const accounts = useQuery(accountsQuery(space.id))
  const [text, setText] = useState('')
  const [failure, setFailure] = useState<Failure>()
  const { busy, error, run } = useAction()
  // The dialog may be closed while a picture is read.
  const gone = useGone()

  function take(read: string | undefined) {
    if (gone.current) return
    if (read === undefined) return setFailure('billUnreadable')
    const bill = parseBill(read)
    if (!bill) return setFailure('billNotABill')
    const input = billInput(bill, accounts.data!.accounts, preferred ?? remembered())
    if (!input) return setFailure('billNoAccount')
    onBill(input)
  }

  return (
    <Dialog title={t('billButton')} onClose={onClose}>
      {!accounts.data ? (
        <Pending queries={[accounts]} />
      ) : (
        <form
          noValidate
          onSubmit={(event) => {
            event.preventDefault()
            take(text)
          }}
        >
          <label className="field">
            <span>{t('billPicture')}</span>
            <input
              type="file"
              accept="image/*"
              disabled={busy}
              onChange={(event) => {
                const file = event.target.files?.[0]
                // The same one can be chosen again.
                event.target.value = ''
                if (!file) return
                setFailure(undefined)
                void run(async () => take(await (await import('./read')).readImage(file)))
              }}
            />
          </label>
          <label className="field">
            <span>{t('billPaste')}</span>
            <textarea rows={4} autoComplete="off" spellCheck={false} value={text} onChange={(event) => setText(event.target.value)} />
          </label>
          {busy && <p role="status">{t('billReading')}</p>}
          {failure && (
            <p className="error" role="alert">
              {t(failure)}
            </p>
          )}
          <ErrorMessage error={error} />
          <Button variant="primary" type="submit" isDisabled={busy || !text.trim()}>
            {t('billFill')}
          </Button>
        </form>
      )}
      <Button variant="link" onPress={onClose}>
        {t('cancel')}
      </Button>
    </Dialog>
  )
}
