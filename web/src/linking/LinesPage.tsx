// The bank lines of an account that no operation fully accounts for.
import { useQuery } from '@tanstack/react-query'
import { ChevronLeft } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useParams, useLocation } from 'react-router'
import { api } from '../api/client'
import { useBooks, useRefresh, type Category } from '../api/queries'
import { useSession } from '../auth/session'
import { formatMoney } from '../money/money'
import { canEdit } from '../operations/actions'
import { writtenDate } from '../operations/fields'
import { useUndo } from '../operations/UndoDialog'
import { Page } from '../shell/Page'
import { Button } from '../ui/Button'
import { Dialog } from '../ui/Dialog'
import { ErrorMessage } from '../ui/ErrorMessage'
import { Field } from '../ui/Field'
import { Money } from '../ui/Money'
import { Pending } from '../ui/Pending'
import { useToast } from '../ui/Toast'
import { useAction } from '../ui/useAction'
import { CategorySelect } from './CategorySelect'
import { bankLinesQuery, type OpenLine } from './queries'
import { BackLink } from '../ui/BackLink'

export function LinesPage() {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const { id } = useParams()
  // Where one came from goes along to the line and back.
  const { state } = useLocation()
  const { books, queries } = useBooks(space.id)
  const query = useQuery(bankLinesQuery(space.id, id!))
  const [creating, setCreating] = useState<OpenLine>()
  const account = books?.accounts.get(id!)
  return (
    <Page title={t('linesTitle')} eyebrow={account?.name}>
      <BackLink>
        <Link to={`/accounts/${id}`} className="back">
          <ChevronLeft aria-hidden="true" />
          {account?.name ?? t('navAccounts')}
        </Link>
      </BackLink>
      {!query.data || !books ? (
        <Pending queries={[query, ...queries]} />
      ) : query.data.length === 0 ? (
        <p className="card">{t('linesNone')}</p>
      ) : (
        <>
          <p className="hint">{t('linesHint')}</p>
          <ul className="card list bank-lines" aria-label={t('linesTitle')}>
            {query.data.map((line) => (
              <li key={line.id}>
                <span className="who">{line.text || t('statementNoText')}</span>
                <Money value={line.amount.amount} currency={line.amount.currency} signed />
                <span className="hint">
                  {writtenDate(line.date)}
                  {line.left.amount !== line.amount.amount &&
                    ` · ${t('lineLeft', { amount: formatMoney(line.left, i18n.language).replace('-', '−') })}`}
                </span>
                {canEdit(account) && (
                  <span className="bank-actions">
                    <Link to={`/accounts/${id}/lines/${line.id}`} state={state} className="button plain" aria-label={`${t('lineLink')} : ${line.text}, ${writtenDate(line.date)}`}>
                      {t('lineLink')}
                    </Link>
                    <Button aria-label={`${t('lineCreate')} : ${line.text}, ${writtenDate(line.date)}`} onPress={() => setCreating(line)}>
                      {t('lineCreate')}
                    </Button>
                  </span>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      {creating && books && <Create line={creating} categories={[...books.categories.values()]} onClose={() => setCreating(undefined)} />}
    </Page>
  )
}

export function Create({ line, categories, onClose }: { line: OpenLine; categories: Category[]; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const refresh = useRefresh()
  const toast = useToast()
  const undo = useUndo()
  const { busy, error, run } = useAction()
  const [payee, setPayee] = useState(line.payee ?? '')
  const [category, setCategory] = useState('')
  return (
    <Dialog title={t('lineCreate')} onClose={onClose}>
      <form
        onSubmit={(event) => {
          event.preventDefault()
          void run(async () => {
            try {
              await api.POST('/spaces/{space}/bank-lines/{id}/operation', {
                params: { path: { space: space.id, id: line.id } },
                body: { payee, category_id: category || null },
              })
            } finally {
              await refresh()
            }
            toast({ message: t('lineMade'), action: { label: t('undo'), run: undo } })
            onClose()
          })
        }}
      >
        <p>{t('lineCreateText', { amount: formatMoney(line.left, i18n.language).replace('-', '−') })}</p>
        <Field label={t('payee')} value={payee} onChange={setPayee} maxLength={100} autoComplete="off" />
        <CategorySelect label={t('category')} categories={categories} value={category} onChange={setCategory} />
        <ErrorMessage error={error} />
        <Button variant="primary" type="submit" isPending={busy}>
          {t('lineCreate')}
        </Button>
        <Button variant="link" onPress={onClose}>
          {t('cancel')}
        </Button>
      </form>
    </Dialog>
  )
}
