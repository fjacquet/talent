import { BackLink } from '../ui/BackLink'
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, Plus, Settings2, UsersRound } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation, useNavigate, useParams } from 'react-router'
import { api, ApiError } from '../api/client'
import { accountsQuery, useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseBalanceInput, typedAmount } from '../lib/amountInput'
import { LoanPanel } from '../loans/LoanPanel'
import { negated } from '../loans/model'
import { Portfolio } from '../invest/Portfolio'
import { LinesLink } from '../linking/LinesLink'
import { Estimate, NeedsNetwork, useOffline } from '../offline/Offline'
import { canEdit } from '../operations/actions'
import { Operations } from '../operations/OperationList'
import { Page } from '../shell/Page'
import type { PageAction } from '../shell/PageActions'
import { AccountStatementLink } from '../statements/StatementLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Confirm } from '../ui/Confirm'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { LogoPicker } from '../ui/LogoPicker'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { useFollowing } from '../ui/useFollowing'
import { useWide } from '../ui/useWide'
import { AccountCurve } from './AccountCurve'
import { arrangement } from './arrange'
import { AccountTotal, Balance, Positions } from './Balance'
import { Below, MinimumForm } from './Minimum'
import { AccountFields, markOf, opening, type Draft } from './fields'
import { Paid } from './Pension'

/** The balance and the operations of an account; with `edit`, the forms that change it. */
export function AccountPage({ edit }: { edit?: boolean }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  const query = useQuery(accountsQuery(space.id))
  if (!query.data) {
    return (
      <Page title={t('navAccounts')}>
        <Pending queries={[query]} />
      </Page>
    )
  }
  const account = query.data.accounts.find((a) => a.id === id)
  if (!account) return <Navigate to="/accounts" replace />
  return <Details key={account.id} account={account} accounts={query.data.accounts} edit={edit} />
}

function Details({ account, accounts, edit }: { account: Account; accounts: Account[]; edit?: boolean }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const [asking, setAsking] = useState<'close' | 'delete'>()
  const { busy, error, run } = useAction()
  const offline = useOffline()
  const wide = useWide()
  const params = { path: { space: space.id, id: account.id } }
  const holder = account.level === 'holder'
  const { balance, cleared_balance: cleared } = account
  const notEmpty = balance && /[1-9]/.test(balance.amount)

  const head = (
    <>
      {account.type === 'invest' && <p className="eyebrow">{t('investCash')}</p>}
      {account.type === 'loan' && <p className="eyebrow">{t('loanDue')}</p>}
      <p className="hero-figure">
        <Balance currency={account.currency} amount={balance && (account.type === 'loan' ? negated(balance.amount) : balance.amount)} emphasis />
      </p>
      <Positions account={account} />
      <AccountTotal account={account} />
      <p>
        <Estimate account={account} />
      </p>
      {account.below && (
        <p>
          <Below account={account} />
        </p>
      )}
      {/* The balance level has no cleared balance: there it is absent for that reason. */}
      {(cleared ? cleared.amount !== balance?.amount : account.balance_out_of_range && account.level !== 'balance') && (
        <p>
          {t('cleared')} <Balance currency={account.currency} amount={cleared?.amount} />
        </p>
      )}
    </>
  )

  const actions: PageAction[] = edit
    ? []
    : [
        { label: t('editAccount'), icon: Settings2, to: `/accounts/${account.id}/edit`, disabled: offline },
        ...(holder ? [{ label: t('sharing'), icon: UsersRound, to: `/accounts/${account.id}/share`, disabled: offline }] : []),
      ]

  return (
    <Page title={account.name} eyebrow={t(`type_${account.type}`)} head={head} actions={actions}>
      <BackLink>
        <Link to={edit ? `/accounts/${account.id}` : '/accounts'} className="back">
          <ChevronLeft aria-hidden="true" />
          {edit ? account.name : t('navAccounts')}
        </Link>
      </BackLink>
      {account.closed && (
        <NeedsNetwork>
        <Card>
          <p>{t('closedText')}</p>
          {holder && (
            <Button
              variant="primary"
              isPending={busy}
              onPress={() =>
                run(async () => {
                  await api.POST('/spaces/{space}/accounts/{id}/reopen', { params })
                  await refresh()
                })
              }
            >
              {t('reopen')}
            </Button>
          )}
          <ErrorMessage error={error} />
        </Card>
        </NeedsNetwork>
      )}
      {!edit && (
        <>
          {offline && (
            <p className="hint">
              {actions.map((a) => a.label).join(', ')} : {t('needsNetwork')}
            </p>
          )}
          {account.level !== 'balance' && (
            <div className="actions account-actions">
              {canEdit(account) && (
                <Link to={`/operations/new?account=${account.id}`} className="button plain">
                  <Plus aria-hidden="true" />
                  {t('enterHere')}
                </Link>
              )}
              <AccountStatementLink account={account} />
              <LinesLink accountId={account.id} />
            </div>
          )}
          {account.pension === '3a' && account.level !== 'balance' && <Paid account={account} />}
          <div className="columns wide">
            {account.level !== 'balance' && (
              <NeedsNetwork>
                {account.type === 'invest' && <Portfolio account={account} />}
                {account.type === 'loan' && <LoanPanel account={account} accounts={accounts} />}
                {wide ? <AccountCurve account={account} /> : <FoldedCurve account={account} />}
              </NeedsNetwork>
            )}
            {account.level === 'balance' ? <p className="card">{t('balanceOnly')}</p> : <Operations account={account} />}
          </div>
        </>
      )}
      {edit && holder && !account.closed && (
        <>
          <h2>{t('logo')}</h2>
          <Card>
            <LogoPicker
              of="accounts"
              id={account.id}
              name={account.name}
              label={t('bankSite')}
              logo={account.logo}
              site={account.logo_site}
              onChange={refresh}
            />
          </Card>
          <h2>{t('account')}</h2>
          <Edit account={account} language={i18n.language} />
        </>
      )}
      {edit && (
        <>
          <h2>{t('arrangement')}</h2>
          <Arrange account={account} accounts={accounts} />
          <MinimumForm account={account} />
        </>
      )}
      {edit && holder && (
        <div className="danger-zone">
          {!account.closed && <Button onPress={() => setAsking('close')}>{t('closeAccount')}</Button>}
          <Button variant="link" className="danger" onPress={() => setAsking('delete')}>
            {t('delete')}
          </Button>
        </div>
      )}
      {asking === 'close' &&
        (notEmpty ? (
          <Dialog title={t('closeTitle', { name: account.name })} onClose={() => setAsking(undefined)}>
            <p>
              {t('stillHolds')} <Balance currency={account.currency} amount={balance.amount} />. {t('emptyFirst')}
            </p>
            <Link to={`/operations/new?empty=${account.id}`} className="button primary">
              {t('makeTransfer')}
            </Link>
            <Button variant="link" onPress={() => setAsking(undefined)}>
              {t('keepAccount')}
            </Button>
          </Dialog>
        ) : (
          <Confirm
            title={t('closeTitle', { name: account.name })}
            confirm={t('closeConfirm')}
            onClose={() => setAsking(undefined)}
            onConfirm={async () => {
              await api.POST('/spaces/{space}/accounts/{id}/close', { params })
              await refresh()
              setAsking(undefined)
            }}
          >
            <p>{t('closeText')}</p>
          </Confirm>
        ))}
      {asking === 'delete' && (
        <DeleteAccount
          account={account}
          onClose={() => setAsking(undefined)}
          onConfirm={async (force) => {
            await api.DELETE('/spaces/{space}/accounts/{id}', { params: { ...params, query: { force } } })
            navigate('/accounts')
            await refresh()
          }}
        />
      )}
    </Page>
  )
}

/** What the account holds goes with it once that is ticked. */
function DeleteAccount({ account, onClose, onConfirm }: { account: Account; onClose: () => void; onConfirm: (force: boolean) => Promise<void> }) {
  const { t } = useTranslation()
  const [force, setForce] = useState(false)
  const hint = useId()
  return (
    <Confirm title={t('deleteTitle', { name: account.name })} confirm={t('deleteAccount')} onClose={onClose} onConfirm={() => onConfirm(force)}>
      <p>{t('deleteAccountText')}</p>
      <label className="check">
        <input type="checkbox" checked={force} aria-describedby={hint} onChange={(event) => setForce(event.target.checked)} />
        {t('deleteAccountForce')}
      </label>
      <p id={hint} className="hint">
        {t('deleteAccountForceText')}
      </p>
    </Confirm>
  )
}

/** Behind its title on a phone; drawn once opened, the curve having no width before. */
function FoldedCurve({ account }: { account: Account }) {
  const { t } = useTranslation()
  const location = useLocation()
  const [open, setOpen] = useState(unfolded.has(location.key))
  // Not on toggle alone: a search replaces the entry, under another key.
  useEffect(() => {
    if (open) unfolded.add(location.key)
    else unfolded.delete(location.key)
  }, [open, location.key])
  // The device's copy has no history.
  if (useOffline()) return null
  return (
    <details
      className="fold curve-fold"
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <h2>{t('accountCurve')}</h2>
      </summary>
      {open && <AccountCurve account={account} />}
    </details>
  )
}

/** The pages whose curve was left open: the way back to a row below finds it at the same height. */
const unfolded = new Set<string>()

function draftOf(account: Account, language: string): Draft {
  const kept = account.opening_balance?.amount ?? '0'
  const amount = account.type === 'loan' ? negated(kept) : kept
  return {
    name: account.name,
    type: account.type,
    currency: account.currency,
    balance: typedAmount(amount, language),
    date: account.opening_date ?? '',
    iban: '',
    note: account.note ?? '',
    pension: account.pension ?? '',
  }
}

function Edit({ account, language }: { account: Account; language: string }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const { draft, before, change, saved } = useFollowing(draftOf(account, language))
  const [dropIban, setDropIban] = useState(false)
  // Typing a new number says enough.
  const dropping = dropIban && !draft.iban

  async function save() {
    const parsed = parseBalanceInput(draft.balance, draft.currency)
    if ('error' in parsed) return
    const changed = (key: keyof Draft) => draft[key] !== before[key]
    // Only what changed: the server refuses some fields by their presence alone.
    const { data } = await api.PATCH('/spaces/{space}/accounts/{id}', {
      params: { path: { space: space.id, id: account.id } },
      body: {
        ...(changed('name') && { name: draft.name }),
        ...(changed('type') && { type: draft.type }),
        ...(changed('currency') && { currency: draft.currency }),
        ...((changed('balance') || changed('currency') || changed('type')) && { opening_balance: opening(draft.type, parsed.amount) }),
        ...(changed('date') && { opening_date: draft.date }),
        // Empty removes it.
        ...((changed('iban') || dropping) && { iban: draft.iban }),
        ...(changed('note') && { note: draft.note }),
        ...(markOf(draft) !== markOf(before) && { pension: markOf(draft) }),
      },
    })
    saved(draftOf(data!, language))
    setDropIban(false)
    await refresh()
    toast({ message: t('saved') })
  }

  return (
    <form
      className="two-sides"
      onSubmit={(event) => {
        event.preventDefault()
        void run(save)
      }}
    >
      <Card>
        <AccountFields
          draft={draft}
          change={change}
          invalid={error instanceof ApiError ? error.field : undefined}
          ibanLast4={account.iban_last4}
        />
        {account.iban_last4 && !draft.iban && (
          <label className="check">
            <input type="checkbox" checked={dropIban} onChange={(event) => setDropIban(event.target.checked)} />
            {t('removeIban')}
          </label>
        )}
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('save')}
        </Button>
      </Card>
    </form>
  )
}

/** One's own arrangement: it changes nothing for the others. */
function Arrange({ account, accounts }: { account: Account; accounts: Account[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  const { draft, change, saved } = useFollowing({ group: account.group ?? '', counted: account.in_total, hidden: account.hidden })
  const { group, counted, hidden } = draft

  async function save() {
    const next = accounts.map((a) => (a.id === account.id ? { ...a, group: group.trim(), in_total: counted, hidden } : a))
    await api.PUT('/spaces/{space}/accounts/view', { params: { path: { space: space.id } }, body: { accounts: arrangement(next) } })
    saved({ group: group.trim(), counted, hidden })
    await refresh()
    toast({ message: t('saved') })
  }

  const groups = [...new Set(accounts.map((a) => a.group).filter(Boolean))]
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        void run(save)
      }}
    >
      <Card>
        <Field label={t('group')} hint={t('optional')} value={group} onChange={(value) => change({ group: value })} maxLength={100} inputProps={{ list: 'groups', autoComplete: 'off' }} />
        <datalist id="groups">
          {groups.map((g) => (
            <option key={g} value={g} />
          ))}
        </datalist>
        <label className="check">
          <input type="checkbox" checked={counted} onChange={(event) => change({ counted: event.target.checked })} />
          {t('countInTotal')}
        </label>
        <label className="check">
          <input type="checkbox" checked={hidden} onChange={(event) => change({ hidden: event.target.checked })} />
          {t('hideFromHome')}
        </label>
        <p className="hint">{t('arrangementHint')}</p>
        <ErrorMessage error={error} />
        <Button type="submit" isPending={busy}>
          {t('saveArrangement')}
        </Button>
      </Card>
    </form>
  )
}
