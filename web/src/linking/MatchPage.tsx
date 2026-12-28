// Linking one bank line to one or several operations, with what is left shown as it changes.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate, useParams, useSearchParams, useLocation } from 'react-router'
import { api, type Operation } from '../api/client'
import { useBooks, useRefresh } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { D, formatMoney, type Money as Amount } from '../money/money'
import { flags } from '../operations/entry'
import { writtenDate } from '../operations/fields'
import { dayOf, operationTitle } from '../operations/OperationRow'
import { useUndo } from '../operations/UndoDialog'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { CategorySelect } from './CategorySelect'
import { asTyped, isZero, minus, sum } from './queries'
import { BackLink } from '../ui/BackLink'

type View = components['schemas']['LineView']
type Books = NonNullable<ReturnType<typeof useBooks>['books']>
type Mode = 'keep' | 'correct' | 'fee'

export function MatchPage() {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id: account, line } = useParams()
  const { state } = useLocation()
  const { books, queries } = useBooks(space.id)
  const query = useQuery({
    queryKey: ['bankLine', space.id, line],
    queryFn: async () => (await api.GET('/spaces/{space}/bank-lines/{id}', { params: { path: { space: space.id, id: line! } } })).data!,
  })
  return (
    <Page title={t('lineTitle')} eyebrow={books?.accounts.get(account!)?.name}>
      <BackLink>
        <Link to={`/accounts/${account}/lines`} state={state} className="back">
          <ChevronLeft aria-hidden="true" />
          {t('linesTitle')}
        </Link>
      </BackLink>
      {!query.data || !books ? <Pending queries={[query, ...queries]} /> : <Match key={line} view={query.data} books={books} />}
    </Page>
  )
}

const sign = (m: Amount | string) => (new D(typeof m === 'string' ? m : m.amount).isNeg() ? 'expense' : 'income')

function Match({ view, books }: { view: View; books: Books }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { id: account } = useParams()
  const navigate = useNavigate()
  const { state } = useLocation()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const { line, candidates } = view
  const currency = line.amount.currency
  const said = (m: Amount) => formatMoney(m, i18n.language).replace('-', '−')
  const written = (amount: string) => asTyped(amount, currency, i18n.language)

  const read = (text: string, of: Amount): Amount | undefined => {
    const parsed = parseAmountInput(text, currency, sign(of))
    return 'error' in parsed || isZero(parsed.amount) ? undefined : parsed.amount
  }
  const added = (now: Record<string, string>, id: string) => {
    const c = candidates.find((x) => x.operation.id === id)
    if (!c) return now
    const taken = candidates.flatMap((x) => (x.operation.id in now ? [minus(read(now[x.operation.id], x.left) ?? '0')] : []))
    const open = sum(currency, line.left, ...taken)
    // What is open of the line, or all of the operation when it is less or of the other sign.
    const fits = sign(open) === sign(c.left) && !isZero(open) && new D(open.amount).abs().lt(new D(c.left.amount).abs())
    return { ...now, [id]: written(fits ? open.amount : c.left.amount) }
  }

  // An operation chosen before coming here (`?operation=`, from a statement) starts ticked.
  const [asked] = useSearchParams()
  /** The part of the line on each chosen operation, as typed, without its sign. */
  const [parts, setParts] = useState<Record<string, string>>(() => added({}, asked.get('operation') ?? ''))
  const [mode, setMode] = useState<Mode>('keep')
  const [feeCategory, setFeeCategory] = useState('')
  const [corrected, setCorrected] = useState<Record<string, string>>({})

  const chosen = candidates.filter((c) => c.operation.id in parts)
  const only = chosen.length === 1 ? chosen[0] : undefined
  // One operation that is not of the amount of the line: what to do about the gap is asked.
  const differs = only && only.left.amount !== line.left.amount && sign(only.left) === sign(line.left)
  const how: Mode = differs ? mode : 'keep'
  const gap = only && sum(currency, line.left, minus(only.left))

  const shares = chosen.map((c) => ({ ...c, share: how === 'keep' ? read(parts[c.operation.id], c.left) : line.left }))
  const left = sum(currency, line.left, ...shares.map((s) => minus(s.share ?? '0')))
  const amountAfter = (o: Operation) => (how === 'keep' ? o.amount : sum(currency, o.amount, gap!))

  // The lines of the one operation as the correction leaves them.
  const several = only && only.operation.splits.length > 1
  const lines = only?.operation.splits.map((s) => ({
    kind: s.kind,
    category_id: s.category_id ?? null,
    refund: s.refund,
    note: s.note ?? '',
    amount:
      how === 'correct'
        ? several
          ? (read(corrected[s.id] ?? written(s.amount.amount), s.amount) ?? sum(currency, '0'))
          : amountAfter(only.operation)
        : s.amount,
    id: s.id,
    ...flags(s),
  }))
  const linesSum = lines && sum(currency, ...lines.map((l) => l.amount))
  const unbalanced = how === 'correct' && several && !isZero(sum(currency, linesSum!, minus(amountAfter(only.operation))))

  // What the balance shows changes by what is corrected, and by all of a planned operation.
  const balance = sum(
    currency,
    ...shares.map(({ operation: o }) => (o.status === 'planned' ? amountAfter(o) : sum(currency, amountAfter(o), minus(o.amount)))),
  )
  const ready = chosen.length > 0 && shares.every((s) => s.share) && !unbalanced

  const choose = (id: string, on: boolean) => {
    setMode('keep')
    setCorrected({})
    setParts((now) => {
      if (on) return added(now, id)
      const { [id]: _, ...rest } = now
      return rest
    })
  }

  async function link() {
    const operations = shares.map(({ operation: o, share }) => ({
      id: o.id,
      version: o.version,
      amount: share!,
      ...(how !== 'keep' && {
        correct: {
          amount: amountAfter(o),
          splits: [
            ...lines!.map(({ id: _, kind, ...rest }) => ({ ...rest, kind: kind as Exclude<typeof kind, 'trade'> })),
            ...(how === 'fee' ? [{ kind: 'category' as const, category_id: feeCategory || null, amount: gap! }] : []),
          ],
        },
      }),
    }))
    try {
      await api.POST('/spaces/{space}/bank-lines/{id}/link', { params: { path: { space: space.id, id: line.id } }, body: { operations } })
    } catch (failure) {
      await refresh()
      throw failure
    }
    toast({ message: t('lineDone'), action: { label: t('undo'), run: undo } })
    // Away first: asked again here, the line is linked and the form would show nothing left.
    navigate(`/accounts/${account}/lines`, { replace: true, state })
    await refresh()
  }

  return (
    <>
      <Card>
        <p>{line.text || t('statementNoText')}</p>
        <p className="hint">{`${writtenDate(line.date)} · ${said(line.amount)}`}</p>
        <p className="statement-gap" role="status" aria-atomic="true">
          {t('lineLeft', { amount: said(left) })}
        </p>
      </Card>
      <h2>{t('lineChoose')}</h2>
      {candidates.length === 0 ? (
        <p className="card">{t('lineNoCandidate')}</p>
      ) : (
        <ul className="card list statement-items" aria-label={t('lineChoose')}>
          {candidates.map(({ operation: o, left: free }) => {
            const title = operationTitle(o, books.accounts, books.categories, t)
            return (
              <li key={o.id}>
                <label className="statement-item">
                  <input type="checkbox" checked={o.id in parts} onChange={(event) => choose(o.id, event.target.checked)} />
                  <span className="who">{title}</span>
                  <span className="amount">{said(o.amount)}</span>
                  <span className="sub">
                    {[writtenDate(dayOf(o)), o.status === 'planned' && t('linePlanned'), free.amount !== o.amount.amount && t('lineOpLeft', { amount: said(free) })]
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                </label>
                {how === 'keep' && o.id in parts && (
                  <Field
                    label={t('linePart', { name: title, currency })}
                    value={parts[o.id]}
                    onChange={(value) => setParts((now) => ({ ...now, [o.id]: value }))}
                    inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
                  />
                )}
              </li>
            )
          })}
        </ul>
      )}
      {differs && (
        <Card>
          <fieldset>
            <legend>{t('lineDifferent', { operation: said(only.left), bank: said(line.left) })}</legend>
            {(['keep', 'correct', 'fee'] as const)
              // The other account holds the amount of a transfer: a gap is a line of its own.
              .filter((m) => m !== 'correct' || only.operation.splits.length > 1 || !only.operation.transfer)
              .map((m) => (
                <label className="check" key={m}>
                  <input type="radio" name="mode" checked={mode === m} onChange={() => setMode(m)} />
                  {t(m === 'keep' ? 'lineKeep' : m === 'correct' ? 'lineCorrect' : 'lineFee', { amount: said(gap!) })}
                </label>
              ))}
          </fieldset>
          {how === 'fee' && (
            <CategorySelect label={t('lineFeeCategory')} categories={[...books.categories.values()]} value={feeCategory} onChange={setFeeCategory} />
          )}
          {how === 'correct' && several && (
            <>
              {only.operation.splits.map((s) =>
                s.kind === 'transfer' ? null : (
                  <Field
                    key={s.id}
                    label={t('lineCorrectLine', { name: books.categories.get(s.category_id ?? '')?.name ?? t('noCategory'), currency })}
                    value={corrected[s.id] ?? written(s.amount.amount)}
                    onChange={(value) => setCorrected((now) => ({ ...now, [s.id]: value }))}
                    inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
                  />
                ),
              )}
              <p className="hint" role="status">
                {t('lineCorrectSum', { sum: said(linesSum!), expected: said(amountAfter(only.operation)) })}
              </p>
            </>
          )}
        </Card>
      )}
      {chosen.length > 0 && <p>{isZero(balance) ? t('lineBalanceSame') : t('lineBalance', { amount: said(balance) })}</p>}
      <ErrorMessage error={error} />
      <Button variant="primary" isDisabled={!ready} isPending={busy} onPress={() => void run(link)}>
        {t('lineSubmit')}
      </Button>
    </>
  )
}
