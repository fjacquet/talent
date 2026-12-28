// A series: what each occurrence is, how often, and its end.
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import { useRefresh, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { CategoryPicker } from '../operations/CategoryPicker'
import { categoryOrder } from '../operations/entry'
import { typed } from '../operations/fields'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { ruleBody, ruleDraft, type Schedule } from './model'
import { RuleFields } from './RuleFields'

/** Everything a change says again, as the series has it. */
export function said(s: Schedule) {
  const { id, account_id, to_account_id, stopped, ended, later, ...rest } = s
  return rest
}

export function SeriesDialog({ series, title, categories, onClose }: { series: Schedule; title: string; categories: Category[]; onClose: () => void }) {
  // As the person saw it: a later reading would pass their change for one made on it, and overwrite the other.
  const [s] = useState(series)
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const params = { path: { space: space.id, id: s.id } }
  const out = s.amount.amount.startsWith('-')
  const transfer = !!s.to_account_id
  // Several lines, another currency on arrival or a fee: the amount is changed by repeating an operation again.
  const fixed = transfer ? !!s.fee || s.received?.currency !== s.amount.currency : (s.splits?.length ?? 0) > 1
  const [amount, setAmount] = useState(() => typed(s.amount.amount.replace('-', ''), i18n.language))
  const [start, setStart] = useState(s.start)
  const [payee, setPayee] = useState(s.payee ?? '')
  const [category, setCategory] = useState(s.splits?.[0]?.category_id ?? null)
  const [draft, setDraft] = useState(() => ruleDraft(s, i18n.language))
  const [invalid, setInvalid] = useState<string>()

  async function save() {
    const rule = ruleBody(draft, s.amount.currency)
    const parsed = parseAmountInput(amount, s.amount.currency, out ? 'expense' : 'income')
    const bad = typeof rule === 'string' ? rule : 'error' in parsed ? 'amount' : !start ? 'start' : undefined
    setInvalid(bad)
    if (typeof rule === 'string' || 'error' in parsed || !start) return
    const { until, count, tolerance, ...kept } = said(s)
    const line = s.splits?.[0]
    await api.PATCH('/spaces/{space}/schedules/{id}', {
      params,
      body: {
        ...kept,
        ...rule,
        start,
        ...(!transfer && { payee: payee.trim() }),
        ...(!fixed && {
          amount: parsed.amount,
          ...(transfer && { received: parsed.amount }),
          ...(!transfer && { splits: [{ ...line, category_id: category, amount: parsed.amount, refund: line?.refund ?? false }] }),
        }),
      },
      // Refused, perhaps as changed meanwhile: opened again, it is read anew.
    }).catch((error: unknown) => {
      void refresh()
      throw error
    })
    onClose()
    toast({ message: t('saved') })
    await refresh()
  }

  return (
    <Dialog title={title} onClose={onClose}>
      <form
        className="series-form"
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          void run(save)
        }}
      >
        <label className="field">
          <span>{t('amount')}</span>
          <input inputMode="decimal" value={amount} readOnly={fixed} aria-invalid={invalid === 'amount' || undefined} onChange={(e) => setAmount(e.target.value)} />
        </label>
        <label className="field">
          <span>{t('repeatStart')}</span>
          <input type="date" value={start} aria-invalid={invalid === 'start' || undefined} onChange={(e) => setStart(e.target.value)} />
        </label>
        {!transfer && (
          <>
            <label className="field">
              <span>{t(out ? 'payeeExpense' : 'payeeIncome')}</span>
              <input value={payee} maxLength={200} autoComplete="off" onChange={(e) => setPayee(e.target.value)} />
            </label>
            {!fixed && (
              <CategoryPicker ordered={categoryOrder(categories, [])} direction={out ? 'expense' : 'income'} value={category} onChange={setCategory} />
            )}
          </>
        )}
        <RuleFields draft={draft} onChange={setDraft} invalid={invalid} />
        {invalid && (
          <p className="error" role="alert">
            {t('repeatUnreadable')}
          </p>
        )}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
        <Button
          variant="link"
          className="danger"
          isDisabled={busy}
          onPress={() =>
            void run(async () => {
              await api.DELETE('/spaces/{space}/schedules/{id}', { params, body: { version: s.version } })
              onClose()
              toast({ message: t('repeatStopped') })
              await refresh()
            })
          }
        >
          {t('repeatStop')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('close')}
        </Button>
      </form>
    </Dialog>
  )
}
