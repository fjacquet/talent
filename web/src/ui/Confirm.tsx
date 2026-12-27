import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from './Button'
import { Dialog } from './Dialog'
import { ErrorMessage } from './ErrorMessage'
import { useAction } from './useAction'

/** Asks before doing. A refusal is said in the dialog, which stays. */
export function Confirm({
  title,
  confirm,
  onConfirm,
  onClose,
  keep,
  children,
}: {
  title: string
  confirm: string
  onConfirm: () => Promise<unknown>
  onClose: () => void
  /** What the way out is called, when « Annuler » would not say it. */
  keep?: string
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const { busy, error, run } = useAction()
  return (
    <Dialog title={title} onClose={onClose}>
      {children}
      <ErrorMessage error={error} />
      <Button variant="primary" isPending={busy} onPress={() => run(onConfirm)}>
        {confirm}
      </Button>
      <Button variant="link" onPress={onClose}>
        {keep ?? t('cancel')}
      </Button>
    </Dialog>
  )
}
