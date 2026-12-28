// « Toujours faire ainsi pour ce libellé »: a rule is made from an operation, shows what it would change,
// and is kept in the list of the known names. A rule is its author's alone.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { formatMoney } from '../money/money'
import { canEdit } from '../operations/actions'
import { tree } from '../operations/CategoryPicker'
import { writtenDate, typed } from '../operations/fields'
import { useUndo } from '../operations/UndoDialog'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { Disc } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'

export type Rule = components['schemas']['ImportRule']
type Changes = components['schemas']['RulePreview']

export function RuleDialog({ start, onClose }: { start: Rule; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books, queries } = useBooks(space.id)
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const [text, setText] = useState(start.text)
  const [sense, setSense] = useState(start.sense)
  const [min, setMin] = useState(start.min ? typed(start.min.amount, i18n.language) : '')
  const [max, setMax] = useState(start.max ? typed(start.max.amount, i18n.language) : '')
  const [account, setAccount] = useState(start.account_id ?? '')
  const [currency, setCurrency] = useState(start.min?.currency ?? start.max?.currency ?? '')
  const [payee, setPayee] = useState(start.payee ?? '')
  const [category, setCategory] = useState(start.category_id ?? '')
  const [excluded, setExcluded] = useState(!!start.excluded)
  const [seen, setSeen] = useState<{ rule: Rule; changes: Changes }>()
  const params = { path: { space: space.id } }

  if (!books) {
    return (
      <Dialog title={t('rule')} onClose={onClose}>
        <Pending queries={queries} />
      </Dialog>
    )
  }
  const accounts = [...books.accounts.values()].filter((a) => canEdit(a) || a.id === account)
  // The rule of an account that is read no longer: another must be chosen, never all of them silently.
  const gone = !!account && !books.accounts.has(account)
  const currencies = [...new Set(accounts.map((a) => a.currency))]
  // The amounts are in the currency of the account when one is named.
  const unit = books.accounts.get(account)?.currency ?? (currency || currencies[0] || 'CHF')
  const amount = (value: string) => {
    if (!value.trim()) return undefined
    const parsed = parseAmountInput(value, unit, 'income')
    return 'error' in parsed ? undefined : parsed.amount
  }
  const checked = (value: string) => {
    const parsed = value.trim() ? parseAmountInput(value, unit, 'income') : undefined
    return parsed && 'error' in parsed ? amountError(t, parsed.error, value, unit) : true
  }

  async function look() {
    const rule: Rule = {
      text,
      sense,
      ...(amount(min) && { min: amount(min) }),
      ...(amount(max) && { max: amount(max) }),
      ...(account && { account_id: account }),
      ...(payee.trim() && { payee: payee.trim() }),
      ...(category && { category_id: category }),
      ...(excluded && { excluded }),
    }
    const { data } = await api.POST('/spaces/{space}/import-rules/preview', { params, body: { rule, ...(start.id && { id: start.id }) } })
    setSeen({ rule, changes: data! })
  }

  async function save(apply: boolean) {
    const body = { rule: seen!.rule, apply }
    const { data } = start.id
      ? await api.PUT('/spaces/{space}/import-rules/{id}', { params: { path: { space: space.id, id: start.id } }, body })
      : await api.POST('/spaces/{space}/import-rules', { params, body })
    await refresh()
    onClose()
    const count = data!.changed
    toast(count ? { message: t('ruleApplied', { count }), action: { label: t('undo'), run: undo } } : { message: t('ruleSaved') })
  }

  const named = (id?: string) => books.categories.get(id ?? '')?.name ?? t('noCategory')
  /** What differs, before and after, in words. */
  const differs = (c: Changes['operations'][number]) =>
    [
      (c.before.payee ?? '') !== (c.after.payee ?? '') && t('ruleChange', { before: c.before.payee || t('nothing'), after: c.after.payee }),
      c.before.category_id !== c.after.category_id && t('ruleChange', { before: named(c.before.category_id), after: named(c.after.category_id) }),
      !c.before.excluded && c.after.excluded && t('excludedLine'),
    ]
      .filter(Boolean)
      .join(' · ')

  if (seen) {
    const count = seen.changes.count
    return (
      <Dialog title={t('rule')} onClose={onClose}>
        <p role="status">{count ? t('ruleTouches', { count }) : t('ruleTouchesNone')}</p>
        {count > 0 && (
          <ul className="list lines">
            {seen.changes.operations.map((c) => (
              <li key={c.id}>
                <span>
                  {writtenDate(c.date)} · {c.before.payee || books.accounts.get(c.account_id)?.name}
                  <small className="hint">{differs(c)}</small>
                </span>
                <Money value={c.amount.amount} currency={c.amount.currency} signed />
              </li>
            ))}
          </ul>
        )}
        {count > seen.changes.operations.length && <p className="hint">{t('knownNamesMore', { more: count - seen.changes.operations.length })}</p>}
        <ErrorMessage error={error} />
        {seen.changes.too_many && <p className="hint">{t('ruleTooMany')}</p>}
        {count > 0 && !seen.changes.too_many && (
          <Button variant="primary" isPending={busy} onPress={() => void run(() => save(true))}>
            {t('ruleApply', { count })}
          </Button>
        )}
        <Button variant={count > 0 && !seen.changes.too_many ? undefined : 'primary'} isDisabled={busy} onPress={() => void run(() => save(false))}>
          {t(count > 0 ? 'ruleOnlyNext' : 'save')}
        </Button>
        <Button variant="link" onPress={() => setSeen(undefined)}>
          {t('ruleBack')}
        </Button>
      </Dialog>
    )
  }

  return (
    <Dialog title={t('rule')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(look)
        }}
      >
        <Field label={t('ruleText')} hint={t('ruleTextHint')} value={text} onChange={setText} isRequired minLength={2} maxLength={200} autoComplete="off" />
        <h3>{t('ruleThen')}</h3>
        <Field label={t('payee')} value={payee} onChange={setPayee} maxLength={100} autoComplete="off" />
        <label className="field">
          <span>{t('category')}</span>
          <select value={category} onChange={(event) => setCategory(event.target.value)}>
            <option value="">{t('ruleKeepCategory')}</option>
            {tree([...books.categories.values()])
              .filter((c) => sense === 'income' || c.sense !== 'income')
              .map((c) => (
                <option key={c.id} value={c.id}>
                  {c.parent_id ? `\u2003${c.name}` : c.name}
                </option>
              ))}
          </select>
        </label>
        <label className="check">
          <input type="checkbox" checked={excluded} onChange={(event) => setExcluded(event.target.checked)} />
          <span>{t('excludedLine')}</span>
        </label>
        {/* The usual gesture is the text and the category; a field that is refused opens what holds it. */}
        <details onInvalidCapture={(event) => (event.currentTarget.open = true)}>
          <summary>{t('ruleDetails')}</summary>
          <fieldset>
            <legend>{t('knownNamesUse')}</legend>
            <div className="segments">
              {(['expense', 'income'] as const).map((s) => (
                <label key={s}>
                  <input type="radio" name="rule-sense" checked={sense === s} onChange={() => setSense(s)} />
                  <span>{t(`known_${s}`)}</span>
                </label>
              ))}
            </div>
          </fieldset>
          <label className="field">
            <span>{t('account')}</span>
            <select value={account} onChange={(event) => setAccount(event.target.value)}>
              <option value="">{t('ruleAnyAccount')}</option>
              {gone && <option value={account}>{t('notShared')}</option>}
              {accounts.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name} ({a.currency})
                </option>
              ))}
            </select>
          </label>
          <Field label={t('ruleMin', { currency: unit })} value={min} onChange={setMin} validate={checked} inputProps={{ inputMode: 'decimal', autoComplete: 'off' }} />
          <Field label={t('ruleMax', { currency: unit })} value={max} onChange={setMax} validate={checked} inputProps={{ inputMode: 'decimal', autoComplete: 'off' }} />
          {!account && currencies.length > 1 && (min.trim() || max.trim()) && (
            <label className="field">
              <span>{t('currency')}</span>
              <select value={unit} onChange={(event) => setCurrency(event.target.value)}>
                {currencies.map((c) => (
                  <option key={c}>{c}</option>
                ))}
              </select>
            </label>
          )}
        </details>
        {gone && <p className="hint">{t('ruleAccountGone')}</p>}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy} isDisabled={gone || (!payee.trim() && !category && !excluded)}>
          {t('ruleSee')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}

/** The rules of who looks: see, change, delete. */
export function RuleList() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { books } = useBooks(space.id)
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const rules = useQuery({
    queryKey: ['rules', space.id],
    queryFn: async () => (await api.GET('/spaces/{space}/import-rules', { params: { path: { space: space.id } } })).data!.rules,
  })
  const [open, setOpen] = useState<Rule>()
  if (!books || !rules.data) return null
  const said = (r: Rule) =>
    [
      t(`known_${r.sense}`),
      r.account_id && (books.accounts.get(r.account_id)?.name ?? t('notShared')),
      r.min && t('ruleFrom', { amount: formatMoney(r.min, i18n.language) }),
      r.max && t('ruleUpTo', { amount: formatMoney(r.max, i18n.language) }),
      r.payee,
      r.category_id && books.categories.get(r.category_id)?.name,
      r.excluded && t('excludedLine'),
    ]
      .filter(Boolean)
      .join(' · ')
  return (
    <section aria-labelledby="rules-title">
      <h2 id="rules-title">{t('rules')}</h2>
      <p className="hint">{t(rules.data.length ? 'rulesMine' : 'rulesNone')}</p>
      {rules.data.length > 0 && (
        <ul className="card list">
          {rules.data.map((r) => (
            <li key={r.id}>
              <button type="button" className="link-row" onClick={() => setOpen(r)}>
                <Disc name={r.text} icon={books.categories.get(r.category_id ?? '')?.icon} color={books.categories.get(r.category_id ?? '')?.color} />
                <span>
                  {r.text}
                  <span className="hint">{said(r)}</span>
                </span>
              </button>
              <Button
                variant="link"
                className="danger"
                isDisabled={busy}
                aria-label={t('ruleDelete', { text: r.text })}
                onPress={() =>
                  void run(async () => {
                    await api.DELETE('/spaces/{space}/import-rules/{id}', { params: { path: { space: space.id, id: r.id! } } })
                    await refresh()
                  })
                }
              >
                {t('delete')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <ErrorMessage error={error} />
      {open && <RuleDialog start={open} onClose={() => setOpen(undefined)} />}
    </section>
  )
}
