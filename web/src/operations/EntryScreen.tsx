// The entry screen: the form, inside the frame of the app.
import { useQuery } from '@tanstack/react-query'
import { QrCode } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Navigate, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { api, type Operation } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import type { BillStart } from '../bills/bill'
import { BillDialog } from '../bills/BillDialog'
import { formatMoney } from '../money/money'
import { hold, queued } from '../offline/queue'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { LogoPicker } from '../ui/LogoPicker'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import type { Written } from './ConflictDialog'
import { EntryForm } from './EntryForm'
import { useUndo } from './UndoDialog'

export function EntryScreen() {
  const { id } = useParams()
  const { key } = useLocation()
  // Another visit, another form.
  return <Screen key={key} id={id} />
}

function Screen({ id }: { id?: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const { key, state } = useLocation()
  // A bill that was read, carried outside the address. `direct`: the screen had been opened by its address.
  const { bill, direct } = (state ?? {}) as { bill?: BillStart; direct?: boolean }
  const [reading, setReading] = useState(false)
  const [search] = useSearchParams()
  const toast = useToast()
  const undo = useUndo()
  const [logoFor, setLogoFor] = useState<Operation>()
  const copy = id ? null : search.get('copy')
  const source = id ?? copy
  const waiting = id ? null : search.get('queued')
  const { me } = useSession()
  // Held while it is corrected, so that it is not sent from under the form; read once no send is running.
  const [held, setHeld] = useState<string>()
  useEffect(() => (waiting ? hold(waiting, () => setHeld(waiting)) : undefined), [waiting])
  const entry = useQuery({
    queryKey: ['entry-queued', waiting, key],
    // Read once: the form keeps what it starts with.
    queryFn: async () => (await queued()).find((e) => e.id === waiting && e.user === me.id && !e.sent) ?? null,
    enabled: !!waiting && held === waiting,
    staleTime: Infinity,
    gcTime: 0,
  })
  const title = t(id || waiting ? 'editOperation' : 'newOperation')
  useEffect(() => {
    document.title = `${title} · ${t('appName')}`
  }, [title, t])
  // Not from the cache: the form starts from what it is given, and keeps it.
  const operation = useQuery({
    // Its own, and for this visit: a copy that another screen read earlier would be the start of the form.
    queryKey: ['entry', space.id, source, key],
    queryFn: async () => (await api.GET('/spaces/{space}/operations/{id}', { params: { path: { space: space.id, id: source! } } })).data!,
    enabled: !!source,
    gcTime: 0,
  })

  // Left while saving: the answer must not go back a second time.
  const left = useRef(false)
  useEffect(() => {
    left.current = false
    return () => {
      left.current = true
    }
  }, [])
  // Back where one came from; an address opened directly leads home.
  const back = () => {
    left.current = true
    return key === 'default' || direct ? navigate('/') : navigate(-1)
  }
  // Once saved or queued, a bill leaves this entry of the history: a reload or Back would fill it in again.
  // In place: a navigation would mount another screen and lose the question of the logo.
  const forgetBill = () => {
    if (bill && !left.current) history.replaceState({ ...history.state, usr: direct ? { direct } : null }, '')
  }
  const again = () => navigate('/operations/new', { replace: true })

  function saved(o: Operation, newPayee: boolean, written: Written) {
    forgetBill()
    if (written === 'none') return left.current ? undefined : back()
    const sign = o.transfer ? '' : o.amount.amount.startsWith('-') ? '−' : '+'
    const amount = sign + formatMoney({ ...o.amount, amount: o.amount.amount.replace('-', '') }, i18n.language)
    const message = o.transfer ? (id ? t('saved') : t('transferSaved', { amount })) : o.payee ? t('savedWith', { amount, payee: o.payee }) : t('savedAmount', { amount })
    if (left.current) return toast({ message })
    // Asked after the saving: the entry never waits for a logo.
    if (newPayee && !id) {
      setLogoFor(o)
      toast({ message })
      return
    }
    const action = !id ? { label: t('enterAnother'), run: () => navigate('/operations/new') } : { label: t('undo'), run: undo }
    // Where nothing was written here, « Défaire » would take back something else.
    toast({ message, ...(written === 'yes' && { action }) })
    // Entered again after a deletion: to the new one, not back to the deleted one.
    if (id && o.id !== id) navigate(`/operations/${o.id}`, { replace: true })
    else back()
  }

  return (
    <div className="entry">
      <header className="entry-top">
        {/* Once saved there is nothing left to cancel. */}
        {logoFor ? (
          <span />
        ) : (
          <Button variant="link" onPress={back}>
            {t('cancel')}
          </Button>
        )}
        <h1>{title}</h1>
        {!id && !waiting && !logoFor && (
          <Button variant="link" className="read-bill" onPress={() => setReading(true)}>
            <QrCode aria-hidden="true" />
            {t('billButton')}
          </Button>
        )}
      </header>
      <div>
        {logoFor ? (
          <NewLogo operation={logoFor} onAgain={again} onDone={back} />
        ) : waiting && !entry.data ? (
          // Sent or erased meanwhile: nothing left to correct.
          entry.data === null ? (
            <Navigate to="/operations" replace />
          ) : (
            <p className="card" role="status">
              {t('sending')}
            </p>
          )
        ) : source && !operation.data ? (
          <div className="entry-body">
            <Pending queries={[operation]} />
          </div>
        ) : (
          <EntryForm
            initial={id ? operation.data : undefined}
            copy={entry.data ? asOperation(entry.data) : bill ? asOperation({ input: bill }) : copy ? operation.data : undefined}
            queued={entry.data ?? undefined}
            bill={!!bill}
            onQueued={() => {
              forgetBill()
              void back()
            }}
            account={search.get('account') ?? undefined}
            empty={search.get('empty') ?? undefined}
            holding={search.get('holding') ?? undefined}
            monthly={search.get('repeat') === 'month'}
            onTraded={() => {
              forgetBill()
              if (!left.current) back()
            }}
            onSaved={saved}
          />
        )}
      </div>
      {reading && (
        <BillDialog
          preferred={search.get('account') ?? undefined}
          onClose={() => setReading(false)}
          onBill={(input) => navigate('/operations/new', { replace: true, state: { bill: input, direct: key === 'default' || direct } })}
        />
      )}
    </div>
  )
}

/** A waiting entry, or a bill that was read, as the form reads an operation that it copies. */
const asOperation = ({ input }: { input: BillStart }) =>
  ({
    account_id: input.account_id,
    amount: input.amount,
    operated_on: input.operated_on,
    payee: input.payee,
    note: input.note,
    project_id: input.project_id,
    splits: (input.splits ?? []).map((s) => ({ ...s, kind: s.kind ?? 'category', refund: s.refund ?? false })),
  }) as Operation

function NewLogo({ operation, onAgain, onDone }: { operation: Operation; onAgain: () => void; onDone: () => void }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  // The form was scrolled down to its button: what follows starts at the top.
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    window.scrollTo(0, 0)
    heading.current?.focus()
  }, [])
  const query = useQuery({
    queryKey: ['operation', space.id, operation.id],
    queryFn: async () => (await api.GET('/spaces/{space}/operations/{id}', { params: { path: { space: space.id, id: operation.id } } })).data!,
  })
  return (
    <div className="entry-body">
      <h2 ref={heading} tabIndex={-1}>
        {t('logoQuestion', { name: operation.payee })}
      </h2>
      <Card>
        <LogoPicker of="payees" id={operation.payee_id!} name={operation.payee!} label={t('payeeSite')} logo={query.data?.logo} onChange={refresh} />
      </Card>
      <Button variant="primary" onPress={onDone}>
        {t('done')}
      </Button>
      <Button onPress={onAgain}>{t('enterAnother')}</Button>
    </div>
  )
}
