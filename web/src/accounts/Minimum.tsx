// The balance under which one wants to be warned, and the warning itself.
import { TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { typed } from '../operations/fields'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'

export function Below({ account }: { account: Account }) {
  const { t } = useTranslation()
  if (!account.below) return null
  return (
    <span className="error below">
      <TriangleAlert aria-hidden="true" />
      {t(`below_${account.below}`)}
    </span>
  )
}

export function MinimumForm({ account }: { account: Account }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [text, setText] = useState(() => (account.minimum ? typed(account.minimum.amount, i18n.language) : ''))
  const [unreadable, setUnreadable] = useState(false)

  async function save() {
    const parsed = text.trim() ? parseBalanceInput(text, account.currency) : undefined
    setUnreadable(!!parsed && 'error' in parsed)
    if (parsed && 'error' in parsed) return
    await api.PUT('/spaces/{space}/accounts/{id}/minimum', {
      params: { path: { space: space.id, id: account.id } },
      body: { minimum: parsed ? parsed.amount : null },
    })
    toast({ message: t('saved') })
    await refresh()
  }

  return (
    <form
      noValidate
      onSubmit={(event) => {
        event.preventDefault()
        void run(save)
      }}
    >
      <Card>
        <label className="field">
          <span>
            {t('minimum')} ({account.currency})
          </span>
          <input inputMode="decimal" value={text} aria-invalid={unreadable || undefined} aria-describedby="minimum-hint" onChange={(e) => setText(e.target.value)} />
        </label>
        <p className="hint" id="minimum-hint">
          {t('minimumText')}
        </p>
        {unreadable && (
          <p className="error" role="alert">
            {t('repeatUnreadable')}
          </p>
        )}
        <ErrorMessage error={error} />
        <Button type="submit" isPending={busy}>
          {t('saveMinimum')}
        </Button>
      </Card>
    </form>
  )
}
