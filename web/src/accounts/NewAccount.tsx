import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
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
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { arrangement } from './arrange'
import { AccountFields, type Draft } from './fields'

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
  const [draft, setDraft] = useState<Draft>({
    name: '',
    type: 'current',
    // That of the accounts there are, most of the time the one wanted.
    currency: accounts[0]?.currency ?? 'CHF',
    balance: '',
    date: today(),
    iban: '',
    note: '',
  })
  const [group, setGroup] = useState('')
  const [counted, setCounted] = useState(true)
  const field = error instanceof ApiError ? error.field : undefined

  async function create() {
    const parsed = parseBalanceInput(draft.balance, draft.currency)
    if ('error' in parsed) return // the field says why
    const { data } = await api.POST('/spaces/{space}/accounts', {
      params: { path: { space: space.id } },
      body: {
        name: draft.name,
        type: draft.type,
        currency: draft.currency,
        iban: draft.iban,
        note: draft.note,
        opening_balance: parsed.amount,
        opening_date: draft.date,
      },
    })
    if (group.trim() || !counted) {
      // The account is there: staying on the form would create it twice.
      await api
        .PUT('/spaces/{space}/accounts/view', {
          params: { path: { space: space.id } },
          body: { accounts: arrangement([...accounts, { ...data!, group: group.trim(), in_total: counted }]) },
        })
        .catch((failure) => toast({ message: errorText(t, failure) }))
    }
    await refresh()
    navigate('/accounts')
  }

  const groups = [...new Set(accounts.map((a) => a.group).filter(Boolean))]
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault()
        void run(create)
      }}
    >
      <Card>
        <AccountFields draft={draft} change={(part) => setDraft({ ...draft, ...part })} invalid={field} />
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
  )
}
