// Where a document stands: the rows read, what it prints beside them, and the rows that were not read.
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { formatMoney } from '../money/money'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Pending } from '../ui/Pending'
import { entryStart, reasonKeys, type Preview } from './model'
import { keepQueue } from './kept'
import { useRows } from './queries'
import type { Books } from './Rows'

const issues = 'https://github.com/fjacquet/go-bankfiles/issues'

export function Proof({ preview, books }: { preview: Preview; books: Books }) {
  const { t, i18n } = useTranslation()
  const money = (amount: string, currency: string) => (currency ? formatMoney({ amount, currency }, i18n.language) : amount)
  const count = preview.read_rows ?? 0
  return (
    <Card className="proof">
      <h2>{t('importProof')}</h2>
      <p>
        {[t('importReadRows', { count }), // A card prints what is owed, the rows say what was paid: beside a printed total, no sum of the other sign.
          !preview.checks?.length && preview.sums?.length && t('importSum', { amounts: preview.sums.map((s) => formatMoney(s, i18n.language)).join(', ') })]
          .filter(Boolean)
          .join(' · ')}
      </p>
      {!!preview.checks?.length && (
        <ul>
          {preview.checks.map((c, i) => (
            <li key={i}>
              {t('importCheckLine', { line: c.line, printed: money(c.printed, c.currency), read: money(c.read, c.currency) })}
              {/[1-9]/.test(c.gap) && <strong> {t('importCheckGap', { gap: money(c.gap, c.currency) })}</strong>}
            </li>
          ))}
        </ul>
      )}
      {preview.format === 'pdf-generic' ? (
        <p className="notice-changed">
          {t('importGuessed')}{' '}
          <a href={issues} target="_blank" rel="noopener">
            {t('importGuessedReport')}
          </a>
        </p>
      ) : (
        preview.unproven && <p className="notice-changed">{t('importUnproven')}</p>
      )}
      {!!preview.counts?.rejected && <Rejected preview={preview} books={books} />}
    </Card>
  )
}

function Rejected({ preview, books }: { preview: Preview; books: Books }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const list = useRows(space.id, preview.id!, 'rejected')
  const accounts = [...books.accounts.values()]
  const id = useId()
  return (
    <>
      <h3>{t('importShow_rejected')}</h3>
      {!list.data ? (
        <Pending queries={[{ data: list.data, error: list.error, refetch: list.refetch }]} />
      ) : (
        <ul>
          {list.data.pages
            .flatMap((p) => p.rows)
            .map((row) => {
              const day = row.operated_on || row.booked_on
              return (
                <li key={row.position}>
                  <code id={`${id}-${row.position}`}>{row.text}</code>
                  <span>
                    {[row.reason && t(reasonKeys[row.reason]), day && dateText(day, i18n.language, { day: 'numeric', month: 'long', year: 'numeric' }), row.amount && formatMoney(row.amount, i18n.language)].filter(Boolean).join(' · ')}
                  </span>
                  <Link to="/operations/new" state={{ bill: entryStart(row, preview, accounts) }} className="button plain" aria-describedby={`${id}-${row.position}`} onClick={keepQueue}>
                    {t('importEnterRow')}
                  </Link>
                </li>
              )
            })}
        </ul>
      )}
      {list.hasNextPage && (
        <Button variant="link" isPending={list.isFetchingNextPage} onPress={() => void list.fetchNextPage()}>
          {t('importMoreRejected')}
        </Button>
      )}
    </>
  )
}
