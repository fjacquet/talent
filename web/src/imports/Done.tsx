// What an import did, whether the balances agree, and what is left to do.
import { ChevronRight, CircleCheck, Undo2 } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Navigate, useLocation, useNavigate } from 'react-router'
import { useBooks } from '../api/queries'
import { useSession } from '../auth/session'
import { dateText } from '../lib/dateInput'
import { add, formatMoney } from '../money/money'
import { Page } from '../shell/Page'
import { BackLink } from '../ui/BackLink'
import { Button } from '../ui/Button'
import { Card } from '../ui/Card'
import { Money } from '../ui/Money'
import type { Queue } from './ImportFlow'
import { reasonKeys, type Outcome, type Reason } from './model'
import { historyQuery } from './queries'
import { StatementLink } from '../statements/StatementLink'
import { checkable } from '../statements/checkable'
import { UndoImport } from './UndoImport'
import { negate } from '../operations/entry'

export function Done({ next, which, from }: { next?: () => void; which: Queue; from?: string }) {
  const { t, i18n } = useTranslation()
  const { space } = useSession()
  const navigate = useNavigate()
  const { books } = useBooks(space.id)
  const [undoing, setUndoing] = useState(false)
  const history = useQuery(historyQuery(space.id))
  // In the history entry, which a reload keeps: counts and balances, no text of a row.
  const state = useLocation().state as Outcome | null
  if (!state) return <Navigate to="/import" replace />
  const { result, taken, files, gaps, reasons, lacking } = state
  const done = taken.added + taken.linked

  return (
    <Page title={t('importDone')} eyebrow={which.files.length > 1 ? t('importFileOf', { n: which.index + 1, count: which.files.length }) : undefined}>
      <BackLink from={from} />
      <div className="done-head">
        <CircleCheck aria-hidden="true" />
        <h2>{t('importUpToDate', { count: done })}</h2>
        <p className="hint">
          {t('importAdded', { count: taken.added })}, {t('importLinked', { count: taken.linked })}.
          {taken.known > 0 && ` ${t('importKnown', { count: taken.known })}`}
          {taken.ignored + taken.rejected > 0 && ` ${t('importOut', { count: taken.ignored + taken.rejected })}`}
        </p>
        {Object.entries(reasons ?? {}).map(([reason, n]) => (
          <p key={reason} className="hint">
            {t('importBecause', { count: n, reason: t(reasonKeys[reason as Reason]) })}
          </p>
        ))}
        {!!result?.missing?.length && <p className="error">{t('importMissing', { amounts: result.missing.map((m) => formatMoney(m, i18n.language)).join(', ') })}</p>}
        {lacking && <p className="error">{t('importMissingFiles')}</p>}
        {!!files && !!gaps && <p className="error">{t('importGapFiles', { count: gaps })}</p>}
        <p className="hint">{files ? t('importManyFiles', { count: files }) : taken.file_name}</p>
      </div>
      {result?.accounts.map((a) => {
        const gap = add(a.talent, negate(a.bank))
        const same = !/[1-9]/.test(gap.amount)
        const account = books?.accounts.get(a.account_id)
        return (
          <Card key={a.account_id} className="balances">
            <h2>
              {account?.name} · {dateText(a.date, i18n.language, { day: 'numeric', month: 'long' })}
            </h2>
            <dl>
              <dt>{t('importInTalent')}</dt>
              <dd>
                <Money value={a.talent.amount} currency={a.talent.currency} />
              </dd>
              <dt>{t('importAtBank')}</dt>
              <dd>
                <Money value={a.bank.amount} currency={a.bank.currency} />
              </dd>
            </dl>
            {same ? (
              <p className="identical">{t('importSame')}</p>
            ) : (
              <>
                <p className="error">{t('importGap', { gap: formatMoney(gap, i18n.language).replace('-', '−') })}</p>
                <p className="hint">{t('importGapWhy')}</p>
              </>
            )}
            {!next && account && checkable(account) && <StatementLink accountId={a.account_id} />}
          </Card>
        )
      })}
      {/* While files remain, nothing here leads away: they would be dropped without a word. */}
      {!next && result && result.uncategorised + result.awaiting > 0 && (
        <ul className="card list todo">
          {result.uncategorised > 0 && (
            <li>
              <Link to="/operations?only=uncategorised">
                <span>{t('importUncategorised', { count: result.uncategorised })}</span>
                <span className="act">{t('importSort')}</span>
                <ChevronRight aria-hidden="true" />
              </Link>
            </li>
          )}
          {result.awaiting > 0 && (
            <li>
              <Link to="/operations?only=awaiting">
                <span>{t('importAwaiting', { count: result.awaiting })}</span>
                <span className="act">{t('importSee')}</span>
                <ChevronRight aria-hidden="true" />
              </Link>
            </li>
          )}
        </ul>
      )}
      {!!history.data?.length && (
        <Link to="/import/control" className="button plain">
          {t('importControl')}
        </Link>
      )}
      {files ? (
        <p className="hint">{t('importUndoEach')}</p>
      ) : (
        <Button variant="link" onPress={() => setUndoing(true)}>
          <Undo2 aria-hidden="true" />
          {t('importUndoThis')}
        </Button>
      )}
      {next ? (
        <Button variant="primary" onPress={next}>
          {t('importNext', { n: which.index + 2, count: which.files.length })}
        </Button>
      ) : (
        <Link to="/operations" className="button primary">
          {t('importSeeOperations')}
        </Link>
      )}
      {undoing && <UndoImport taken={taken} onClose={() => setUndoing(false)} onDone={() => navigate('/import', { replace: true })} />}
    </Page>
  )
}
