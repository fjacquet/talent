// The accounts of the file: an unknown one is created from what the file says, or an existing one
// chosen. Also the way to change one already recognised.
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { amountError, type AccountType } from '../accounts/fields'
import { typeIcons } from '../accounts/AccountMark'
import { ApiError } from '../api/client'
import { accountsQuery } from '../api/queries'
import { useSession } from '../auth/session'
import { parseBalanceInput } from '../lib/amountInput'
import { today } from '../lib/dateInput'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Pending } from '../ui/Pending'
import { useAction } from '../ui/useAction'
import type { components } from '../api/schema'
import type { PreviewAccount } from './model'
import { Select } from './Select'

type Choices = NonNullable<components['schemas']['ImportChoices']['accounts']>
type Draft = { existing: string; name: string; type: AccountType; balance: string; date: string; create: boolean }

const idOf = (a: PreviewAccount) => `${a.key} ${a.currency}`

export function AccountStep({
  accounts,
  changing,
  which,
  choose,
  onClose,
}: {
  accounts: PreviewAccount[]
  changing: boolean
  which?: string
  choose: (accounts: Choices) => Promise<unknown>
  onClose?: () => void
}) {
  const { t } = useTranslation()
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
          existing: a.account_id ?? '',
          name: a.suggested?.name ?? '',
          type: (a.suggested?.type as AccountType) ?? 'current',
          balance: a.suggested?.opening_balance.amount ?? '0',
          date: a.suggested?.opening_date ?? today(),
        },
      ]),
    ),
  )
  const refused = error instanceof ApiError ? error.field : undefined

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
      choices.push({ ...who, create: { name: d.name, type: d.type, opening_balance: parsed.amount, opening_date: d.date } })
    }
    await choose(choices)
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
            const others = query.data.accounts.filter((x) => x.currency === a.currency && !x.closed && (x.level === 'edit' || x.level === 'holder'))
            return (
              <Card key={idOf(a)}>
                <p className="facts-line">
                  <strong>{[a.name, a.currency].filter(Boolean).join(' · ')}</strong>
                  {a.key && <span className="hint">{t('importNumber', { number: a.key })}</span>}
                </p>
                {d.create ? (
                  <>
                    <Field label={t('name')} value={d.name} onChange={(name) => set({ name })} isRequired maxLength={100} autoComplete="off" error={refused === 'name' ? t('error_invalid_request') : undefined} />
                    <Select label={t('type')} value={d.type} onChange={(event) => set({ type: event.target.value as AccountType })}>
                        {(Object.keys(typeIcons) as AccountType[]).map((type) => (
                          <option key={type} value={type}>
                            {t(`type_${type}`)}
                          </option>
                        ))}
                      </Select>
                    <Field
                      label={t('openingBalance')}
                      hint={t('importOpeningHint')}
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
                {!changing && (d.create ? others.length > 0 : true) && (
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
