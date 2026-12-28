// « Répéter… » : a series that starts from an operation there is.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, type Operation } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { newId } from '../lib/newId'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { ruleBody, ruleDraft, type RuleDraft } from './model'
import { RuleFields } from './RuleFields'

type Props = { operation: Pick<Operation, 'id' | 'amount'>; rhythm?: Pick<RuleDraft, 'every' | 'unit'>; onClose: () => void }

export function RepeatDialog({ operation, rhythm, onClose }: Props) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [draft, setDraft] = useState(() => ({ ...ruleDraft(), ...rhythm }))
  // The same one if the answer is lost and the button pressed again.
  const [id] = useState(newId)
  const [invalid, setInvalid] = useState<string>()

  async function save() {
    const rule = ruleBody(draft, operation.amount.currency)
    setInvalid(typeof rule === 'string' ? rule : undefined)
    if (typeof rule === 'string') return
    await api.POST('/spaces/{space}/schedules', {
      params: { path: { space: space.id } },
      body: { id, from_operation: operation.id, ...rule },
    })
    onClose()
    toast({ message: t('repeated') })
    await refresh()
  }

  return (
    <Dialog title={t('repeatTitle')} onClose={onClose}>
      <form
        className="series-form"
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          void run(save)
        }}
      >
        <RuleFields draft={draft} onChange={setDraft} invalid={invalid} />
        {invalid && (
          <p className="error" role="alert">
            {t('repeatUnreadable')}
          </p>
        )}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('repeatSave')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('close')}
        </Button>
      </form>
    </Dialog>
  )
}
