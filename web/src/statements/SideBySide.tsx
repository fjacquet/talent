// A statement on a computer: the bank at the left, Talent at the right, the gap always above.
// Pointing at one shows the other; arrows move, Space marks, Enter links.
import { useQuery } from '@tanstack/react-query'
import { Lock } from 'lucide-react'
import { memo, useMemo, useState, type KeyboardEvent, type ReactNode, type SyntheticEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import type { components } from '../api/schema'
import { useSession } from '../auth/session'
import { Create } from '../linking/LinesPage'
import { formatMoney, type Money as Amount } from '../money/money'
import { writtenDate } from '../operations/fields'
import { dayOf, operationTitle } from '../operations/OperationRow'
import { useUndo } from '../operations/UndoDialog'
import { Button } from '../ui/Button'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Money } from '../ui/Money'
import { useAmountsHidden } from '../theme'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { useItems, type Books, type View } from './items'
import { bankRows, likely, nextToLink, type BankRow } from './sides'

type Candidate = components['schemas']['LineView']['candidates'][number]
type Side = 'bank' | 'talent'
/** What a row of either side is, read from the page: the handlers are on the whole. */
type At = { side: Side; id: string }

const at = (target: EventTarget): At | undefined => {
  const row = (target as HTMLElement).closest<HTMLElement>('[data-id]')
  return row ? { side: row.dataset.side as Side, id: row.dataset.id! } : undefined
}
const show = (id?: string) => id && document.getElementById(id)?.scrollIntoView({ block: 'nearest' })

export function SideBySide({ view, books, editable, queryKey, children }: { view: View; books: Books; editable: boolean; queryKey: string[]; children: ReactNode }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const navigate = useNavigate()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const { shown, ticked, rows: items, search, setSearch, tick, mark } = useItems(view, books, queryKey)
  const lines = useMemo(() => bankRows(view), [view])
  const [hovered, setHovered] = useState<At>()
  const [focused, setFocused] = useState<At>()
  /** The line of the bank that is being worked on: it stays while one goes to the other side. */
  const [picked, setPicked] = useState<string>()
  const [creating, setCreating] = useState(false)

  const line = lines.find((l) => l.id === picked)
  const toLink = editable && line?.left ? { ...line, left: line.left } : undefined
  const asked = useQuery({
    queryKey: ['bankLine', space.id, toLink?.id],
    enabled: !!toLink,
    queryFn: async () => (await api.GET('/spaces/{space}/bank-lines/{id}', { params: { path: { space: space.id, id: toLink!.id } } })).data!,
  })
  const candidates = toLink ? (asked.data?.candidates ?? []) : []
  const probable = toLink ? likely(toLink, candidates) : []

  const pointed = hovered ?? focused ?? (picked ? { side: 'bank' as const, id: picked } : undefined)
  const marked = new Set(
    pointed?.side === 'bank'
      ? [...(lines.find((l) => l.id === pointed.id)?.operations ?? []), ...(pointed.id === picked ? probable.map((c) => c.operation.id) : [])]
      : lines.filter((l) => l.operations.includes(pointed?.id ?? '')).map((l) => l.id),
  )

  /** Puts what is left of the picked line on an operation that the likely list proposes for it, and on no other. */
  function link(operation: string) {
    const c = probable.find((x) => x.operation.id === operation)
    if (busy || !toLink || !c) return
    const next = nextToLink(lines, toLink.id)
    const from = document.activeElement
    void run(async () => {
      try {
        const params = { path: { space: space.id, id: toLink.id } }
        await api.POST('/spaces/{space}/bank-lines/{id}/link', { params, body: { operations: [{ id: c.operation.id, version: c.operation.version, amount: c.left }] } })
      } finally {
        await refresh()
      }
      toast({ message: t('lineDone'), action: { label: t('undo'), run: undo } })
      // On to the next one to link, or to what is left to do.
      requestAnimationFrame(() => {
        // Someone who has gone elsewhere stays there; a pressed button that left the page leaves the focus on
        // the body, or on the title where `useRefresh` puts it.
        if (![from, document.body, document.querySelector('main h1')].includes(document.activeElement)) return
        ;(document.getElementById(`line-${next}`) ?? document.querySelector<HTMLElement>('.bench-actions button'))?.focus()
      })
    })
  }

  function focus(event: SyntheticEvent) {
    const row = at(event.target)
    setFocused(row)
    if (row?.side === 'bank') {
      setPicked(row.id)
      show(lines.find((l) => l.id === row.id)?.operations.map((id) => `op-${id}`)[0])
    } else if (row) {
      const on = lines.find((l) => l.operations.includes(row.id))
      show(on && `line-${on.id}`)
    }
  }

  function keys(event: KeyboardEvent<HTMLElement>) {
    const target = event.target as HTMLElement
    const side = target.dataset.row as Side | undefined
    if (!side || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    const all = (selector: string) => [...event.currentTarget.querySelectorAll<HTMLElement>(selector)]
    let to: HTMLElement | null | undefined
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      const list = all(`[data-row="${side}"]`)
      to = list[list.indexOf(target) + (event.key === 'ArrowDown' ? 1 : -1)]
    } else if (event.key === 'ArrowRight' && side === 'bank') {
      to = all('.bench-likely [data-row]')[0] ?? all('.pointed [data-row="talent"]')[0] ?? all('[data-row="talent"]')[0]
    } else if (event.key === 'ArrowLeft' && side === 'talent') {
      to = (picked && document.getElementById(`line-${picked}`)) || all('[data-row="bank"]')[0]
    } else if (event.key === 'Enter' && side === 'bank') {
      // One likely operation: that is the one chosen. Several: go and choose.
      if (probable.length === 1 && at(target)?.id === picked) link(probable[0].operation.id)
      else to = all('.bench-likely [data-row]')[0]
      if (!to) return event.preventDefault()
    } else if (event.key === 'Enter' && target instanceof HTMLInputElement) {
      const { id } = at(target)!
      if (probable.some((c) => c.operation.id === id)) link(id)
      // Any other is chosen on the page of the line, where it is seen before it is linked.
      else if (toLink && candidates.some((c) => c.operation.id === id)) navigate(`/accounts/${view.account_id}/lines/${toLink.id}?operation=${id}`)
    } else return
    event.preventDefault()
    to?.focus()
  }

  return (
    <div
      className="bench"
      onKeyDown={keys}
      onFocus={focus}
      onClick={(event) => at(event.target)?.side === 'bank' && focus(event)}
      onPointerOver={(event) => setHovered(at(event.target))}
      onPointerLeave={() => setHovered(undefined)}
      onBlur={(event) => !event.currentTarget.contains(event.relatedTarget) && setFocused(undefined)}
    >
      <div className="card bench-bar">{children}</div>
      {editable && <p className="hint bench-keys">{t('sidesKeys')}</p>}
      <section aria-labelledby="sides-bank">
        <div className="bench-head">
          <h2 id="sides-bank">{t('sidesBank')}</h2>
          <p className="hint" role="status">
            {lines.length === 0 ? t('sidesNoLine') : view.unlinked.length === 0 ? t('sidesAllLinked') : t('sidesToLink', { count: view.unlinked.length })}
          </p>
        </div>
        <ul className="card list">
          {lines.map((l) => (
            <Line key={l.id} line={l} picked={l.id === picked} pointed={marked.has(l.id)} />
          ))}
        </ul>
      </section>
      <section aria-labelledby="sides-talent">
        <div className="bench-head">
          <h2 id="sides-talent">{t('sidesTalent')}</h2>
          <p className="hint" role="status">
            {t('statementCount', { ticked, others: items.length - ticked })}
          </p>
        </div>
        <label className="field">
          <span>{t('statementSearch')}</span>
          <input type="search" value={search} maxLength={100} onChange={(event) => setSearch(event.target.value)} />
        </label>
        <ErrorMessage error={tick.error ?? error ?? asked.error} />
        <div className="bench-scroll">
          {toLink && asked.data && (
            <div className="card bench-likely">
              <h3>{t('sidesFor', { line: toLink.text || t('statementNoText'), amount: formatMoney(toLink.left, i18n.language).replace('-', '−') })}</h3>
              {probable.length === 0 ? (
                <p className="hint">{t('sidesNoLikely')}</p>
              ) : (
                <ul>
                  {probable.map((c) => (
                    <Likely key={c.operation.id} candidate={c} books={books} busy={busy} onLink={() => link(c.operation.id)} />
                  ))}
                </ul>
              )}
              <span className="bank-actions">
                <Link to={`/accounts/${view.account_id}/lines/${toLink.id}`} className="button plain">
                  {t('sidesOtherLink')}
                </Link>
                <Button onPress={() => setCreating(true)}>{t('lineCreate')}</Button>
              </span>
            </div>
          )}
          {shown.length === 0 ? (
            <p className="card">{t(items.length === 0 ? 'statementNoOperation' : 'noMatch')}</p>
          ) : (
            <ul className="card list statement-items" aria-label={t('statementOperations')} onChange={(event) => mark(at(event.target)!.id, (event.target as EventTarget as HTMLInputElement).checked)}>
              {shown.map((r) => (
                <Operation
                  key={r.operation.id}
                  id={r.operation.id}
                  title={r.title}
                  amount={r.amount}
                  sub={r.sub}
                  ticked={r.ticked}
                  partial={!!r.partial}
                  editable={editable}
                  pointed={marked.has(r.operation.id)}
                />
              ))}
            </ul>
          )}
        </div>
      </section>
      {creating && asked.data && <Create line={asked.data.line} categories={[...books.categories.values()]} onClose={() => setCreating(false)} />}
    </div>
  )
}

const said = (m: Amount) => <Money value={m.amount} currency={m.currency} signed />

const Line = memo(function Line({ line, picked, pointed }: { line: BankRow; picked: boolean; pointed: boolean }) {
  const { t, i18n } = useTranslation()
  // Drawn again by itself: nothing it is given changes.
  useAmountsHidden()
  const state = !line.left
    ? line.here
      ? t('sidesHere', { amount: formatMoney(line.here, i18n.language).replace('-', '−') })
      : t('sidesLinked')
    : line.left.amount === line.amount.amount
      ? t('sidesOpen')
      : t('lineLeft', { amount: formatMoney(line.left, i18n.language).replace('-', '−') })
  return (
    <li data-side="bank" data-id={line.id} className={pointed ? 'pointed' : undefined}>
      <button type="button" id={`line-${line.id}`} data-row="bank" aria-current={picked || undefined} className="bench-line">
        <span className="who">{line.text || t('statementNoText')}</span>
        {said(line.amount)}
        <span className="hint">{`${writtenDate(line.date)} · ${state}`}</span>
      </button>
    </li>
  )
})

type Row = { id: string; title: string; amount: string; sub: string; ticked: boolean; partial: boolean; editable: boolean; pointed: boolean }

const Operation = memo(function Operation({ id, title, amount, sub, ticked, partial, editable, pointed }: Row) {
  const { t } = useTranslation()
  const text = (
    <>
      <span className="who">{title}</span>
      <span className="amount">{amount}</span>
      <span className="sub">{sub}</span>
    </>
  )
  return (
    <li id={`op-${id}`} data-side="talent" data-id={id} className={pointed ? 'pointed' : undefined}>
      {editable ? (
        <label className="statement-item">
          {/* The list above hears the change: its rows are drawn again only when they change. */}
          <input type="checkbox" data-row="talent" checked={ticked} onChange={() => {}} />
          {text}
        </label>
      ) : (
        <Link to={`/operations/${id}`} data-row="talent" className="statement-item">
          <Lock aria-hidden="true" />
          {text}
        </Link>
      )}
      {editable && partial && (
        <Link to={`/operations/${id}`} className="button link">
          {t('splitTwo')} : {title}
        </Link>
      )}
    </li>
  )
})

function Likely({ candidate: { operation: o, left }, books, busy, onLink }: { candidate: Candidate; books: Books; busy: boolean; onLink: () => void }) {
  const { t } = useTranslation()
  const title = operationTitle(o, books.accounts, books.categories, t)
  return (
    <li data-side="talent" data-id={o.id}>
      <span className="who">{title}</span>
      {said(left)}
      <span className="hint">{[writtenDate(dayOf(o)), o.status === 'planned' && t('linePlanned')].filter(Boolean).join(' · ')}</span>
      <button type="button" data-row="talent" className="button" aria-label={`${t('lineLink')} : ${title}, ${writtenDate(dayOf(o))}`} disabled={busy} onClick={onLink}>
        {t('lineLink')}
      </button>
    </li>
  )
}
