// Provisions: the goals that come back. What they ask this month, their gestures, and those the
// repeating operations suggest. No money moves here.
import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { amountError } from '../accounts/fields'
import { api } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { typed, writtenDate } from '../operations/fields'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { useAction } from '../ui/useAction'
import { proposals, toSetAside } from './model'
import type { Goal } from './queries'

/** « À mettre de côté ce mois », nothing when nothing is asked. */
export function ToSetAside({ goals }: { goals: Goal[] }) {
  const { t } = useTranslation()
  const sums = toSetAside(goals)
  if (!sums.length) return null
  return (
    <>
      {t('toSetAsideMonth')}{' '}
      {sums.map(({ amount, currency }, i) => (
        <span key={currency}>
          {i > 0 && ` ${t('and')} `}
          <Money value={amount} currency={currency} />
        </span>
      ))}
    </>
  )
}

/** What the month still asks of each goal, and the bills that are due. Nothing when there is neither. */
export function ThisMonth({ goals }: { goals: Goal[] }) {
  const { t } = useTranslation()
  const now = today()
  const due = (goal: Goal) => !!goal.every_months && !!goal.due_on && goal.due_on <= now
  // What has just been set aside stays, with its way back.
  const todo = goals.filter((goal) => goal.asked_this_month || due(goal) || goal.undo === 'put')
  if (!todo.length) return null
  return (
    <section aria-labelledby="this-month" className="this-month">
      <h2 id="this-month">{t('toDoThisMonth')}</h2>
      <p>
        <ToSetAside goals={goals} />
      </p>
      <ul className="card list lines" aria-labelledby="this-month">
        {todo.map((goal) => (
          <li key={goal.id}>
            <div className="todo-goal">
              <Link to={`/goals/${goal.id}`}>
                <span className="name">{goal.name}</span>
                {goal.asked_this_month && <Money value={goal.asked_this_month.amount} currency={goal.asked_this_month.currency} />}
              </Link>
              {due(goal) && <span className="hint">{t('billDue', { date: writtenDate(goal.due_on!) })}</span>}
              {goal.every_months && <ProvisionGestures goal={goal} named payable={due(goal)} />}
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

/** « Mettre de côté », « Payée » and the way back, of one provision. named: among others, each says whose it is. */
export function ProvisionGestures({ goal, named, payable = true }: { goal: Goal; named?: boolean; payable?: boolean }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const [paying, setPaying] = useState(false)
  const path = { space: space.id, id: goal.id }
  const body = { version: goal.version }
  // Read again after a refusal too: another device may have been there first.
  const act = (gesture: () => Promise<unknown>) =>
    void run(async () => {
      try {
        await gesture()
      } finally {
        await refresh()
      }
    })
  const label = (text: string) => (named ? `${text} : ${goal.name}` : undefined)
  const ask = goal.monthly && !goal.set_this_month ? goal.monthly : undefined
  return (
    <div className="provision-gestures">
      {ask && (
        <Button isDisabled={busy} onPress={() => act(() => api.POST('/spaces/{space}/goals/{id}/set-aside', { params: { path }, body }))}>
          {t('setAside')} <Money value={ask.amount} currency={ask.currency} />
          {named && <span className="sr-only"> : {goal.name}</span>}
        </Button>
      )}
      {payable && (
        <Button isDisabled={busy} aria-label={label(t('provisionPaid'))} onPress={() => setPaying(true)}>
          {t('provisionPaid')}
        </Button>
      )}
      {goal.undo && (
        <Button
          variant="link"
          isDisabled={busy}
          aria-label={label(t(`undo_${goal.undo}`))}
          onPress={() => act(() => api.POST('/spaces/{space}/goals/{id}/undo', { params: { path }, body }))}
        >
          {t(`undo_${goal.undo}`)}
        </Button>
      )}
      <ErrorMessage error={error} />
      {paying && <Payment goal={goal} onClose={() => setPaying(false)} />}
    </div>
  )
}

function Payment({ goal, onClose }: { goal: Goal; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const { busy, error, run } = useAction()
  const { currency } = goal.target
  const [amount, setAmount] = useState(() => typed(goal.target.amount, i18n.language))
  const [retarget, setRetarget] = useState(false)
  // The version seen when the dialog opened: a payment made elsewhere meanwhile refuses this one.
  const [version] = useState(goal.version)
  const read = (text: string) => parseAmountInput(text, currency, 'income')
  return (
    <Dialog title={`${t('provisionPaid')} : ${goal.name}`} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          const parsed = read(amount)
          if ('error' in parsed) return // the field says why
          void run(async () => {
            try {
              await api.POST('/spaces/{space}/goals/{id}/paid', {
                params: { path: { space: space.id, id: goal.id } },
                body: { version, amount: parsed.amount, retarget },
              })
              onClose()
            } finally {
              await refresh()
            }
          })
        }}
      >
        <Field
          label={t('provisionAmount', { currency })}
          hint={t('provisionNext', { date: writtenDate(goal.due_on!), count: goal.every_months })}
          value={amount}
          onChange={setAmount}
          isRequired
          validate={(text) => {
            const parsed = read(text)
            if ('error' in parsed) return parsed.error === 'minus' ? t('amountSign') : amountError(t, parsed.error, text, currency)
            return /[1-9]/.test(parsed.amount.amount) || t('amountSign')
          }}
          inputProps={{ inputMode: 'decimal', autoComplete: 'off' }}
        />
        <label className="check">
          <input type="checkbox" checked={retarget} onChange={(event) => setRetarget(event.target.checked)} />
          <span>{t('provisionRetarget')}</span>
        </label>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}

/** The repeating expenses that have no provision yet. */
export function Proposals({ goals }: { goals: Goal[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const now = today()
  const series = useQuery({
    queryKey: ['schedules', space.id, 'all'],
    queryFn: async () => (await api.GET('/spaces/{space}/schedules', { params: { path: { space: space.id } } })).data!.schedules,
  })
  const found = proposals(series.data ?? [], goals, now)
  if (!found.length) return null
  return (
    <section aria-labelledby="proposed">
      <h2 id="proposed">{t('proposedProvisions')}</h2>
      <ul className="card list budget-lines">
        {found.map((p) => (
          <li key={p.id}>
            <Link to="/goals/new" state={p}>
              <span className="name">
                <Plus aria-hidden="true" /> <span className="sr-only">{t('newProvision')} : </span>
                {p.name}
              </span>
              <Money value={p.amount.amount} currency={p.amount.currency} />
              <span className="hint">{t('everyMonths', { count: p.every })}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
