import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router'
import { api, ApiError } from '../api/client'
import { accountsQuery, useRefresh, type Account } from '../api/queries'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Disc } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { newId } from '../lib/newId'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { arrangement } from './arrange'
import { BankPicker } from './BankPicker'
import { AccountFields, markOf, opening, type Draft } from './fields'
import { currencyOf, loadBanks, readIban, type Bank } from './iban'

export function NewAccount() {
  const { t } = useTranslation()
  const { space } = useSession()
  const query = useQuery(accountsQuery(space.id))
  return (
    <Page title={t('newAccount')}>
      <Link to="/accounts" className="back">
        {t('cancel')}
      </Link>
      {query.data ? <Form accounts={query.data.accounts} /> : <Pending queries={[query]} />}
    </Page>
  )
}

function Form({ accounts }: { accounts: Account[] }) {
  const { t } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const refresh = useRefresh()
  const toast = useToast()
  const { busy, error, run } = useAction()
  // Only what the person typed or picked: the rest follows the bank, and so never writes over it.
  const [typed, setTyped] = useState<Partial<Draft> & { site?: string }>({})
  const [banks, setBanks] = useState<Bank[]>([])
  const [picking, setPicking] = useState(false)
  const [picked, setPicked] = useState<Bank>()
  useEffect(() => void loadBanks().then(setBanks), [])
  const read = readIban(typed.iban ?? '', banks)
  const bank = read?.bank ?? picked
  const draft: Draft = {
    name: typed.name ?? bank?.name.slice(0, 100) ?? '',
    type: typed.type ?? 'current',
    // Else that of the accounts there are, most of the time the one wanted.
    currency: typed.currency ?? read?.currency ?? (picked && currencyOf(picked.country)) ?? accounts[0]?.currency ?? 'CHF',
    balance: typed.balance ?? '',
    date: typed.date ?? today(),
    iban: typed.iban ?? '',
    note: typed.note ?? '',
    pension: typed.pension ?? '',
  }
  const site = typed.site ?? bank?.site ?? ''
  const change = (part: Partial<Draft> & { site?: string }) => {
    if (part.iban !== undefined) setPicked(undefined)
    setTyped((before) => ({ ...before, ...part }))
  }
  const [group, setGroup] = useState('')
  // One id for this form: pressed again after a lost answer, it makes no second account.
  const [id] = useState(newId)
  // Until the box is touched it follows the mark, as the server does.
  const [choice, setCounted] = useState<boolean>()
  const counted = choice ?? !markOf(draft)
  const field = error instanceof ApiError ? error.field : undefined

  async function create() {
    const parsed = parseBalanceInput(draft.balance, draft.currency)
    if ('error' in parsed) return // the field says why
    let answer
    try {
      answer = await api.POST('/spaces/{space}/accounts', {
        params: { path: { space: space.id } },
        body: {
          id,
          name: draft.name,
          type: draft.type,
          currency: draft.currency,
          iban: draft.iban,
          note: draft.note,
          opening_balance: opening(draft.type, parsed.amount),
          opening_date: draft.date,
          pension: markOf(draft),
        },
      })
    } catch (failure) {
      // The first sending arrived, and the form has changed since.
      if (!(failure instanceof ApiError && failure.code === 'id_unavailable')) throw failure
      toast({ message: t('firstSaved') })
      await refresh()
      return navigate('/accounts')
    }
    const { data } = answer
    if (group.trim() || counted === Boolean(markOf(draft))) {
      // The account is there: staying on the form would create it twice.
      await api
        .PUT('/spaces/{space}/accounts/view', {
          params: { path: { space: space.id } },
          body: { accounts: arrangement([...accounts, { ...data!, group: group.trim(), in_total: counted }]) },
        })
        .catch((failure) => toast({ message: errorText(t, failure) }))
    }
    if (bank && site.trim()) {
      // Not waited for: the account is made, and the search of a site can be slow.
      void api
        .PUT('/spaces/{space}/accounts/{id}/logo', { params: { path: { space: space.id, id: data!.id } }, body: { site: site.trim() } })
        .then(refresh, (failure) => toast({ message: errorText(t, failure) }))
    }
    await refresh()
    navigate('/accounts')
  }

  const groups = [...new Set(accounts.map((a) => a.group).filter(Boolean))]
  return (
    <>
      <form
        className="two-sides"
        onSubmit={(event) => {
          event.preventDefault()
          void run(create)
        }}
      >
        <Card>
          <AccountFields
            draft={draft}
            change={change}
            invalid={field}
            underIban={
              <>
                <p role="status" className={bank ? 'bank-found' : 'hint'}>
                  {bank ? (
                    <>
                      <Disc name={bank.name} />
                      <span>
                        <strong>{bank.name}</strong> {t('bankProposed')}
                      </span>
                    </>
                  ) : (
                    read && banks.length > 0 && t('bankUnknown')
                  )}
                </p>
                {bank && (
                  <Field
                    label={t('bankSite')}
                    hint={t('logoHint')}
                    value={site}
                    onChange={(site) => change({ site })}
                    maxLength={2000}
                    autoComplete="off"
                    inputProps={{ inputMode: 'url', autoCapitalize: 'none', spellCheck: false }}
                  />
                )}
                {!read?.bank && banks.length > 0 && (
                  <Button variant="link" onPress={() => setPicking(true)}>
                    {t('chooseBank')}
                  </Button>
                )}
              </>
            }
          />
          <Field label={t('group')} hint={t('optional')} value={group} onChange={setGroup} maxLength={100} inputProps={{ list: 'groups', autoComplete: 'off' }} />
          <datalist id="groups">
            {groups.map((g) => (
              <option key={g} value={g} />
            ))}
          </datalist>
          <label className="check">
            <input type="checkbox" checked={counted} onChange={(event) => setCounted(event.target.checked)} />
            {t('countInTotal')}
          </label>
        </Card>
        <p className="hint">{t('newAccountHint')}</p>
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('createAccount')}
        </Button>
      </form>
      {/* Outside the form, so that Enter in the search does not create the account. */}
      {picking && (
        <BankPicker
          banks={banks}
          onClose={() => setPicking(false)}
          onPick={(picked) => {
            setPicked(picked)
            setPicking(false)
          }}
        />
      )}
    </>
  )
}
