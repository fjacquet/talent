// On the page of an operation: what is to be paid back of an expense, or what money received pays.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { amountError } from '../accounts/fields'
import { api, type Operation } from '../api/client'
import { useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { parseAmountInput } from '../lib/amountInput'
import { writtenDate } from '../operations/fields'
import { useOffline } from '../offline/Offline'
import type { Money as Amount } from '../money/money'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { proposed, sumOf, type Claim } from './order'
import { operationClaimsQuery } from './queries'

export function ClaimPart({ operation: o, editable }: { operation: Operation; editable: boolean }) {
  const { space } = useSession()
  const offline = useOffline()
  const plain = o.state === 'posted' && !o.transfer
  const query = useQuery({ ...operationClaimsQuery(space.id, o.id), enabled: !offline && plain })
  if (offline || !plain || !query.data) return null
  const { claim, candidates, parts } = query.data
  if (o.amount.amount.startsWith('-')) return <Expected operation={o} claim={claim} editable={editable} />
  const linked = parts.filter((p) => p.refund_id === o.id)
  if (!candidates.length && !linked.length) return null
  // A new answer starts the ticks again.
  return <Links key={JSON.stringify(linked)} operation={o} candidates={candidates} linked={linked} editable={editable} />
}

function Figures({ claim }: { claim: Claim }) {
  const { t } = useTranslation()
  return (
    <dl className="facts">
      {(
        [
          ['claimExpected', claim.amount],
          ['claimReceived', claim.received],
          ['claimLeft', claim.left],
        ] as const
      ).map(([label, amount]) => (
        <div key={label}>
          <dt>{t(label)}</dt>
          <dd>
            <Money value={amount.amount} currency={amount.currency} />
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Expected({ operation: o, claim, editable }: { operation: Operation; claim?: Claim; editable: boolean }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const [asking, setAsking] = useState(false)
  const path = { space: space.id, id: o.id }

  const set = async (amount: Amount, from?: string) => {
    await api.PUT('/spaces/{space}/operations/{id}/claim', { params: { path }, body: { amount, ...(from && { from }) } })
  }
  const remove = async () => {
    await api.DELETE('/spaces/{space}/operations/{id}/claim', { params: { path } })
  }
  const close = async (action: 'close' | 'reopen') => {
    await api.POST('/spaces/{space}/operations/{id}/claim/{action}', { params: { path: { ...path, action } } })
  }
  /** Does, says it, and offers the inverse. */
  const act = (does: () => Promise<void>, said: string, inverse: () => Promise<void>) =>
    void run(async () => {
      await does()
      await refresh()
      toast({ message: t(said), action: { label: t('undo'), run: () => void run(() => inverse().then(refresh)) } })
    })

  if (!claim) {
    if (!editable) return null
    return (
      <>
        <Button onPress={() => setAsking(true)}>{t('claimAsk')}</Button>
        <ErrorMessage error={error} />
        {asking && (
          <AskDialog
            spent={{ ...o.amount, amount: o.amount.amount.slice(1) }}
            onClose={() => setAsking(false)}
            onAsk={async (amount, from) => {
              await set(amount, from)
              setAsking(false)
              await refresh()
              toast({ message: t('claimAsked'), action: { label: t('undo'), run: () => void run(() => remove().then(refresh)) } })
            }}
          />
        )}
      </>
    )
  }
  return (
    <Card>
      <h2>{claim.from_name ? t('claimOf', { name: claim.from_name }) : t('claimTitle')}</h2>
      <Figures claim={claim} />
      {claim.closed && <p className="hint">{t('claimClosed')}</p>}
      {editable && (
        <div className="actions">
          {claim.closed && (
            <Button isDisabled={busy} onPress={() => act(() => close('reopen'), 'claimReopened', () => close('close'))}>
              {t('claimReopen')}
            </Button>
          )}
          {!claim.closed && Number(claim.left.amount) > 0 && (
            <Button isDisabled={busy} onPress={() => act(() => close('close'), 'claimClosedNow', () => close('reopen'))}>
              {t('claimClose')}
            </Button>
          )}
          <Button
            variant="link"
            isDisabled={busy}
            onPress={() => act(remove, 'claimCancelled', () => set(claim.amount, claim.from_name).then(() => (claim.closed ? close('close') : undefined)))}
          >
            {t('claimCancel')}
          </Button>
        </div>
      )}
      <ErrorMessage error={error} />
      <Link to="/claims">{t('claims')}</Link>
    </Card>
  )
}

function AskDialog({ spent, onClose, onAsk }: { spent: Amount; onClose: () => void; onAsk: (amount: Amount, from: string) => Promise<void> }) {
  const { t, i18n } = useTranslation()
  const { busy, error, run } = useAction()
  const [amount, setAmount] = useState(i18n.language === 'fr' ? spent.amount.replace('.', ',') : spent.amount)
  const [from, setFrom] = useState('')
  const parsed = (text: string) => parseAmountInput(text, spent.currency, 'income')
  return (
    <Dialog title={t('claimAsk')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          const read = parsed(amount)
          if (!('error' in read)) void run(() => onAsk(read.amount, from.trim()))
        }}
      >
        <Field
          label={t('claimExpected')}
          value={amount}
          onChange={setAmount}
          isRequired
          validate={(text) => {
            const read = parsed(text)
            return 'error' in read ? amountError(t, read.error, text, spent.currency) : true
          }}
          inputProps={{ autoComplete: 'off', inputMode: 'decimal' }}
        />
        <Field label={t('claimFrom')} value={from} onChange={setFrom} inputProps={{ autoComplete: 'off' }} />
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('claimSave')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}

type Part = { operation_id: string; amount: Amount }

function Links({ operation: o, candidates, linked: all, editable }: { operation: Operation; candidates: Claim[]; linked: Part[]; editable: boolean }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const typed = (amount: string) => (i18n.language === 'fr' ? amount.replace('.', ',') : amount)
  const { currency } = o.amount
  // A link to an expense that one may not change stays as it is: it counts, and is never sent.
  const mine = (p: Part) => candidates.some((c) => c.operation_id === p.operation_id)
  const linked = all.filter(mine)
  const kept = all.filter((p) => !mine(p)).map((p) => p.amount)
  const parsed = (text: string) => parseAmountInput(text, currency, 'income')
  // The text of the amount of each ticked claim; nothing is ticked but what is linked.
  const [ticked, setTicked] = useState<Record<string, string>>(() => Object.fromEntries(linked.map((p) => [p.operation_id, typed(p.amount.amount)])))
  const amounts = (without?: string) => [
    ...kept,
    ...Object.entries(ticked).flatMap(([id, text]) => {
      const read = parsed(text)
      return id === without || 'error' in read ? [] : [read.amount]
    }),
  ]
  const total = sumOf(currency, amounts())

  const put = async (links: Part[]) => {
    await api.PUT('/spaces/{space}/operations/{id}/refunds', { params: { path: { space: space.id, id: o.id } }, body: { links } })
  }
  const save = () =>
    void run(async () => {
      const links: Part[] = []
      for (const [operation_id, text] of Object.entries(ticked)) {
        const read = parsed(text)
        if ('error' in read) return // the field says why
        links.push({ operation_id, amount: read.amount })
      }
      const before = linked.map(({ operation_id, amount }) => ({ operation_id, amount }))
      await put(links)
      await refresh()
      toast({ message: t('claimLinked'), action: { label: t('undo'), run: () => void run(() => put(before).then(refresh)) } })
    })

  return (
    <Card>
      <h2>{t('claimLink')}</h2>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          save()
        }}
      >
        <fieldset className="ticks" disabled={busy || !editable}>
          <legend className="sr-only">{t('claimLink')}</legend>
          {candidates.map((c) => {
            const id = c.operation_id
            const name = [c.payee || c.from_name, writtenDate(c.on)].filter(Boolean).join(', ')
            const offer = proposed(o.amount, amounts(id), c.left)
            return (
              <div key={id} className="claim-tick">
                <label className="check">
                  <input
                    type="checkbox"
                    checked={id in ticked}
                    disabled={!(id in ticked) && !offer}
                    onChange={(event) =>
                      setTicked(({ [id]: _, ...rest }) => (event.target.checked && offer ? { ...rest, [id]: typed(offer.amount) } : rest))
                    }
                  />
                  <span>
                    {name}
                    <small className="hint">
                      {t('claimLeft')} <Money value={c.left.amount} currency={c.left.currency} />
                    </small>
                  </span>
                </label>
                {id in ticked && (
                  <Field
                    label={t('claimAmountFor', { name })}
                    value={ticked[id]}
                    onChange={(value) => setTicked((before) => ({ ...before, [id]: value }))}
                    isRequired
                    validate={(text) => {
                      const read = parsed(text)
                      return 'error' in read ? amountError(t, read.error, text, currency) : true
                    }}
                    inputProps={{ autoComplete: 'off', inputMode: 'decimal' }}
                  />
                )}
              </div>
            )
          })}
        </fieldset>
        <p role="status">
          {t('claimSum')} <Money value={total.amount} currency={currency} />
        </p>
        <ErrorMessage error={error} />
        {editable && candidates.length > 0 && (
          <Button type="submit" isPending={busy}>
            {t('claimSaveLinks')}
          </Button>
        )}
      </form>
      <Link to="/claims">{t('claims')}</Link>
    </Card>
  )
}
