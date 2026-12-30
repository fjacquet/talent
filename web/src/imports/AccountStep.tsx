// The accounts of the file: an unknown one is created from what the file says, or an existing one
// chosen. Also the way to change one already recognised.
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { amountError, type AccountType } from '../accounts/fields'
import { loadBanks, readIban, type Bank } from '../accounts/iban'
import { typeIcons } from '../accounts/AccountMark'
import { api, ApiError } from '../api/client'
import { accountsQuery, useRefresh } from '../api/queries'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { newId } from '../lib/newId'
import { today } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Disc } from '../ui/Disc'
import { ErrorMessage } from '../ui/ErrorMessage'
import { errorText } from '../ui/errorText'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import type { components } from '../api/schema'
import { ibanIn, type Preview, type PreviewAccount } from './model'
import { Select } from './Select'
import { canEdit } from '../operations/actions'

type Choices = NonNullable<components['schemas']['ImportChoices']['accounts']>
/** `name` and `site` are only what was typed: else they follow the bank. */
type Draft = { id: string; existing: string; name?: string; site?: string; type: AccountType; balance: string; date: string; create: boolean }

const idOf = (a: PreviewAccount) => `${a.key} ${a.currency}`

export function AccountStep({
  accounts,
  changing,
  named,
  securities,
  which,
  file,
  choose,
  onClose,
}: {
  accounts: PreviewAccount[]
  changing: boolean
  /** A history names its accounts in words: there is no number to show. */
  named?: boolean
  /** A file of securities: it goes to an account of securities. */
  securities?: boolean
  which?: string
  /** The file of the preview, while the app holds it: it says the bank of a new account. */
  file?: File
  choose: (accounts: Choices) => Promise<Preview>
  onClose?: () => void
}) {
  const { t } = useTranslation()
  const refresh = useRefresh()
  const toast = useToast()
  const { space } = useSession()
  const query = useQuery(accountsQuery(space.id))
  const { busy, error, run } = useAction()
  const shown = accounts.filter((a) => changing || !a.account_id)
  const [drafts, setDrafts] = useState<Record<string, Draft>>(() =>
    Object.fromEntries(
      shown.map((a) => [
        idOf(a),
        {
          create: !a.account_id,
          // Of the account to make: the same creation sent again makes no second one.
          id: newId(),
          existing: a.account_id ?? '',
          type: (a.suggested?.type as AccountType) ?? 'current',
          balance: a.suggested?.opening_balance.amount ?? '0',
          date: a.suggested?.opening_date ?? today(),
        },
      ]),
    ),
  )
  const refused = error instanceof ApiError ? error.field : undefined

  // An account of the name a history gives is proposed, so that it is not made a second time.
  const loaded = !!query.data
  useEffect(() => {
    if (!named || changing || !query.data) return
    setDrafts((all) => {
      const next = { ...all }
      for (const a of shown) {
        const same = query.data.accounts.filter(
          (x) => x.currency === a.currency && canEdit(x) && x.name.localeCompare(a.key, undefined, { sensitivity: 'base' }) === 0,
        )
        if (same.length === 1) next[idOf(a)] = { ...next[idOf(a)], create: false, existing: same[0].id }
      }
      return next
    })
  }, [loaded])

  const [banks, setBanks] = useState<Record<string, Bank>>({})
  useEffect(() => {
    if (!file) return
    void Promise.all([file.text(), loadBanks()]).then(([text, list]) =>
      setBanks(
        Object.fromEntries(
          shown.flatMap((a) => {
            const iban = ibanIn(text, a.key)
            const bank = iban && readIban(iban, list)?.bank
            return bank ? [[idOf(a), bank]] : []
          }),
        ),
      ),
    )
  }, [file])
  // The name the file gives, else that of the bank, else one made of the number.
  const nameOf = (a: PreviewAccount) => drafts[idOf(a)].name ?? (a.name || banks[idOf(a)]?.name.slice(0, 100) || a.suggested?.name || '')
  const siteOf = (a: PreviewAccount) => drafts[idOf(a)].site ?? banks[idOf(a)]?.site ?? ''

  async function send() {
    const choices: Choices = []
    for (const a of shown) {
      const d = drafts[idOf(a)]
      const who = { key: a.key, currency: a.currency }
      if (!d.create) {
        choices.push({ ...who, account_id: d.existing })
        continue
      }
      const parsed = parseBalanceInput(d.balance, a.currency)
      if ('error' in parsed) return // the field says why
      choices.push({ ...who, create: { id: d.id, name: nameOf(a), type: d.type, opening_balance: parsed.amount, opening_date: d.date } })
    }
    const preview = await choose(choices)
    for (const a of shown) {
      const site = siteOf(a).trim()
      const id = preview.accounts?.find((x) => idOf(x) === idOf(a))?.account_id
      if (!drafts[idOf(a)].create || !banks[idOf(a)] || !site || !id) continue
      // Not waited for: the account is made, and the search of a site can be slow.
      void api
        .PUT('/spaces/{space}/accounts/{id}/logo', { params: { path: { space: space.id, id } }, body: { site } })
        .then(refresh, (failure) => toast({ message: errorText(t, failure) }))
    }
    onClose?.()
  }

  return (
    <Page title={t(changing ? 'importAccount' : 'newAccount')} eyebrow={which}>
      {onClose ? (
        <Button variant="link" className="back" onPress={onClose}>
          {t('cancel')}
        </Button>
      ) : (
        <Link to="/import" className="back">
          {t('importBack')}
        </Link>
      )}
      {!changing && <p>{t('importUnknownAccount')}</p>}
      {!query.data ? (
        <Pending queries={[query]} />
      ) : (
        <form
          onSubmit={(event) => {
            event.preventDefault()
            void run(send)
          }}
        >
          {shown.map((a) => {
            const d = drafts[idOf(a)]
            const set = (part: Partial<Draft>) => setDrafts((all) => ({ ...all, [idOf(a)]: { ...all[idOf(a)], ...part } }))
            const others = query.data.accounts.filter((x) => x.currency === a.currency && canEdit(x) && (!securities || x.type === 'invest'))
            return (
              <Card key={idOf(a)}>
                <p className="facts-line">
                  <strong>{[a.name, a.currency].filter(Boolean).join(' · ')}</strong>
                  {a.key && <span className="hint">{named ? a.key : t('importNumber', { number: a.key })}</span>}
                </p>
                {d.create ? (
                  <>
                    {banks[idOf(a)] && (
                      <p className="bank-found">
                        <Disc name={banks[idOf(a)].name} />
                        <span>
                          <strong>{banks[idOf(a)].name}</strong> {t('bankProposed')}
                        </span>
                      </p>
                    )}
                    <Field label={t('name')} value={nameOf(a)} onChange={(name) => set({ name })} isRequired maxLength={100} autoComplete="off" error={refused === 'name' ? t('error_invalid_request') : undefined} />
                    <Select label={t('type')} value={d.type} onChange={(event) => set({ type: event.target.value as AccountType })}>
                        {(securities ? (['invest'] as AccountType[]) : (Object.keys(typeIcons) as AccountType[]).filter((type) => type !== 'loan')).map((type) => (
                          <option key={type} value={type}>
                            {t(`type_${type}`)}
                          </option>
                        ))}
                      </Select>
                    <Field
                      label={t('openingBalance')}
                      hint={t(named ? 'importOpeningHistory' : 'importOpeningHint')}
                      value={d.balance}
                      onChange={(balance) => set({ balance })}
                      isRequired
                      validate={(text) => {
                        const parsed = parseBalanceInput(text, a.currency)
                        return 'error' in parsed ? amountError(t, parsed.error, text, a.currency) : true
                      }}
                      inputProps={{ autoComplete: 'off' }}
                    />
                    <Field label={t('openingDate')} value={d.date} onChange={(date) => set({ date })} isRequired inputProps={{ type: 'date' }} />
                    {banks[idOf(a)] && (
                      <Field
                        label={t('bankSite')}
                        hint={t('logoHint')}
                        value={siteOf(a)}
                        onChange={(site) => set({ site })}
                        maxLength={2000}
                        autoComplete="off"
                        inputProps={{ inputMode: 'url', autoCapitalize: 'none', spellCheck: false }}
                      />
                    )}
                  </>
                ) : (
                  <Select label={t('account')} value={d.existing} onChange={(event) => set({ existing: event.target.value })} required>
                      <option value="">{t('importPick')}</option>
                      {others.map((x) => (
                        <option key={x.id} value={x.id}>
                          {x.name}
                        </option>
                      ))}
                    </Select>
                )}
                {(d.create ? others.length > 0 : a.suggested) && (
                  <Button variant="link" onPress={() => set({ create: !d.create })}>
                    {t(d.create ? 'importExisting' : 'importCreate')}
                  </Button>
                )}
              </Card>
            )
          })}
          <ErrorMessage error={error} />
          <Button variant="primary" type="submit" isPending={busy}>
            {t(shown.every((a) => !drafts[idOf(a)].create) ? 'importContinue' : 'importCreateContinue')}
          </Button>
        </form>
      )}
    </Page>
  )
}
